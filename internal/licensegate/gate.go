// Package licensegate wires the cluster license contract to a live cluster
// identity and exposes the runtime gate shared by API and Worker (plan
// §3.3, work package 4). Rules fixed here:
//
//   - Every process start must confirm the real kube-system UID from the
//     Kubernetes API before any license state exists; caches never survive a
//     restart.
//   - While running, identity is re-confirmed at most 60 seconds apart. A
//     transient Kubernetes API failure may keep the last confirmed state for
//     at most StaleWindow (5 minutes); past that the gate reports
//     IDENTITY_UNAVAILABLE (management mode).
//   - Reading a different UID or an invalid license refuses immediately with
//     no grace window.
package licensegate

import (
	"context"
	"sync"
	"time"

	"ops-platform/internal/license"
)

// StaleWindow bounds how long a transient identity-read failure may keep the
// last confirmed state. RefreshInterval is the required background cadence.
const (
	StaleWindow     = 5 * time.Minute
	RefreshInterval = 60 * time.Second
)

// IdentitySource performs one live kube-system UID read. Implementations must
// never serve cached values: the gate owns all caching policy.
type IdentitySource interface {
	ConfirmIdentity(ctx context.Context) (string, error)
}

// Snapshot is the state API, Worker and the page render. EvaluatedAt is when
// the underlying license verification last ran against a live identity read.
type Snapshot struct {
	Status      license.Status
	LicenseID   string
	ClusterUID  string
	Detail      string
	EvaluatedAt time.Time
	ConfirmedAt time.Time
}

// Gate is safe for concurrent use.
type Gate struct {
	trust    *license.TrustSet
	token    func() string
	identity IdentitySource
	now      func() time.Time

	mu          sync.Mutex
	confirmed   bool
	uid         string
	evaluated   license.Status
	payload     *license.Payload
	detail      string
	evaluatedAt time.Time
	confirmedAt time.Time
}

func NewGate(trust *license.TrustSet, token func() string, identity IdentitySource) *Gate {
	return &Gate{trust: trust, token: token, identity: identity, now: time.Now}
}

// Refresh runs one evaluation cycle against a live identity read.
func (g *Gate) Refresh(ctx context.Context) {
	uid, err := g.identity.ConfirmIdentity(ctx)
	now := g.now().UTC()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.evaluatedAt = now
	if err != nil {
		// Transient failure: the last confirmed identity may stand only inside
		// StaleWindow; past it the process must drop into management mode.
		if !g.confirmed || now.Sub(g.confirmedAt) > StaleWindow {
			g.confirmed = false
			g.evaluated = license.StatusIdentityUnavailable
			g.payload = nil
			g.detail = "cluster identity read failed: " + err.Error()
		} else {
			status, p, rejection := license.Evaluate(g.trust, g.token(), g.uid, true)
			if status != license.StatusActive {
				g.evaluated = status
				g.payload = p
				if rejection != nil {
					g.detail = rejection.Detail
				}
			}
		}
		return
	}
	g.confirmed = true
	g.confirmedAt = now
	if g.uid != "" && g.uid != uid {
		// A different cluster identity refuses immediately, with no grace.
		g.uid = uid
		g.evaluated = license.StatusClusterMismatch
		g.payload = nil
		g.detail = "running cluster identity changed to " + uid
		return
	}
	g.uid = uid
	status, payload, perr := license.Evaluate(g.trust, g.token(), uid, true)
	g.evaluated = status
	g.payload = payload
	g.detail = ""
	if perr != nil {
		g.detail = perr.Detail
	}
}

// Snapshot reports the current state, applying the stale window to whatever
// was last evaluated. Callers branch on Status only, never on Detail.
func (g *Gate) Snapshot() Snapshot {
	now := g.now().UTC()
	g.mu.Lock()
	defer g.mu.Unlock()
	s := Snapshot{
		Status:      g.evaluated,
		Detail:      g.detail,
		EvaluatedAt: g.evaluatedAt,
		ConfirmedAt: g.confirmedAt,
	}
	if g.payload != nil {
		s.LicenseID = g.payload.LicenseID
	}
	s.ClusterUID = g.uid
	if g.confirmed && !g.evaluatedAt.IsZero() && now.Sub(g.confirmedAt) > StaleWindow {
		s.Status = license.StatusIdentityUnavailable
		s.Detail = "license evaluation is stale beyond the confirmed-identity window"
	}
	return s
}

// Run refreshes on the required cadence until ctx is done. The first cycle
// runs immediately: a process may not serve before its first live identity
// confirmation.
func (g *Gate) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 || interval > RefreshInterval {
		interval = RefreshInterval
	}
	g.Refresh(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.Refresh(ctx)
		}
	}
}
