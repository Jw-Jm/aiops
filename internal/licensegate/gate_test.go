package licensegate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"ops-platform/internal/license"
)

type fakeIdentity struct {
	calls int
	uid   string
	err   error
}

func (f *fakeIdentity) ConfirmIdentity(ctx context.Context) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.uid, nil
}

func fixture(t *testing.T) (*license.TrustSet, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	trust, err := license.NewTrustSet(license.TrustEntry{Issuer: "issuer-a", KeyID: "k1", PublicKey: pub})
	if err != nil {
		t.Fatalf("trust: %v", err)
	}
	return trust, priv
}

func tokenFor(t *testing.T, priv ed25519.PrivateKey, uid string) string {
	t.Helper()
	token, err := license.SignToken(priv, "k1", license.Payload{
		SchemaVersion: license.SchemaVersion, Product: license.Product,
		LicenseID: "lic-test", Issuer: "issuer-a", ClusterUID: uid,
		Entitlement: license.EntitlementAll, Validity: license.ValidityPerpetual,
		IssuedAt: "2026-11-24T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return token
}

func TestGateRequiresLiveIdentityBeforeServing(t *testing.T) {
	trust, priv := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	gate := NewGate(trust, func() string { return tokenFor(t, priv, identity.uid) }, identity)

	// Before the first refresh nothing is confirmed: management mode.
	if s := gate.Snapshot(); s.Status != "" {
		t.Fatalf("unconfirmed gate reports %q", s.Status)
	}
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusActive {
		t.Fatalf("want ACTIVE, got %s (%s)", s.Status, s.Detail)
	}
	if identity.calls != 1 {
		t.Fatalf("identity reads: %d", identity.calls)
	}
}

func TestGateTransientFailureWithinStaleWindow(t *testing.T) {
	trust, priv := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	gate := NewGate(trust, func() string { return tokenFor(t, priv, identity.uid) }, identity)
	gate.Refresh(context.Background())

	identity.err = errors.New("api blip")
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusActive {
		t.Fatalf("transient failure inside window must keep ACTIVE, got %s", s.Status)
	}

	// A failure that started inside the window still expires it: shift the
	// confirmed timestamp beyond the window and the next snapshot degrades.
	gate.mu.Lock()
	gate.confirmedAt = gate.confirmedAt.Add(-StaleWindow - time.Second)
	gate.mu.Unlock()
	if s := gate.Snapshot(); s.Status != license.StatusIdentityUnavailable {
		t.Fatalf("stale confirmation must degrade, got %s", s.Status)
	}
}

func TestGateClusterChangeRefusesImmediately(t *testing.T) {
	trust, priv := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	gate := NewGate(trust, func() string { return tokenFor(t, priv, identity.uid) }, identity)
	gate.Refresh(context.Background())

	identity.uid = "22222222-2222-4222-8222-222222222222"
	gate.Refresh(context.Background())
	s := gate.Snapshot()
	if s.Status != license.StatusClusterMismatch {
		t.Fatalf("cluster change must refuse immediately, got %s", s.Status)
	}
	identity.err = errors.New("api blip")
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusClusterMismatch {
		t.Fatalf("cluster mismatch has no grace window, got %s", s.Status)
	}
}

func TestGateInvalidLicenseRefusesWithoutGrace(t *testing.T) {
	trust, priv := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	current := tokenFor(t, priv, identity.uid)
	gate := NewGate(trust, func() string { return current }, identity)
	gate.Refresh(context.Background())

	// Swap the served license for one signed outside the trust set: the gate
	// must refuse immediately, with no grace window.
	_, other := mustOtherKey(t)
	current = tokenFor(t, other, identity.uid)
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusInvalid {
		t.Fatalf("invalid license must refuse immediately, got %s", s.Status)
	}
	// And a transient identity failure must not mask the refusal.
	identity.err = errors.New("api blip")
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusInvalid {
		t.Fatalf("invalid license has no grace window, got %s", s.Status)
	}
}

func mustOtherKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	return pub, priv
}

func TestGateMissingLicenseReportsMissing(t *testing.T) {
	trust, _ := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	gate := NewGate(trust, func() string { return "" }, identity)
	gate.Refresh(context.Background())
	if s := gate.Snapshot(); s.Status != license.StatusMissing {
		t.Fatalf("want MISSING, got %s", s.Status)
	}
}

func TestGateIdentityOutageDoesNotHideRemovedLicense(t *testing.T) {
	trust, priv := fixture(t)
	identity := &fakeIdentity{uid: "11111111-1111-4111-8111-111111111111"}
	token := tokenFor(t, priv, identity.uid)
	gate := NewGate(trust, func() string { return token }, identity)
	gate.Refresh(t.Context())
	token = ""
	identity.err = errors.New("temporary outage")
	gate.Refresh(t.Context())
	if gate.Snapshot().Status != license.StatusMissing {
		t.Fatal("cached identity masked removed license")
	}
}
