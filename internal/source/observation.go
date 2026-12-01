package source

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
)

// CollectionObservation describes collection proof, never adapter query admission.
type CollectionObservation struct {
	State          string     `json:"state"`
	Reason         string     `json:"reason"`
	CheckedAt      time.Time  `json:"checkedAt"`
	SourceRevision int64      `json:"sourceRevision"`
	RequiredKinds  int        `json:"requiredKinds"`
	HealthyKinds   int        `json:"healthyKinds"`
	LastObservedAt *time.Time `json:"lastObservedAt"`
}

type collectionCheckpoint struct {
	GVR, Digest, Kind               string
	At                              time.Time
	Listed, Probe                   *time.Time
	Connected, Continuous, HasError bool
}

func collectionObservation(s SourceRegistration, active bool, now time.Time, checkpoints []collectionCheckpoint) *CollectionObservation {
	out := &CollectionObservation{State: "unknown", Reason: "collection_proof_unavailable", CheckedAt: now, SourceRevision: s.Revision}
	if s.Status != "active" || !active {
		out.State, out.Reason = "disabled", "registration_disabled"
		return out
	}
	if !s.ScopeSupported() {
		out.State, out.Reason = "incompatible", "incompatible_data_scope_mapping"
		return out
	}
	if s.SourceType != "kubernetes" {
		return out
	}
	required := kubernetes.CoreRequiredGVRs()
	out.RequiredKinds = len(required)
	digest := evidence.BindingScopeDigest(evidence.Binding{Tenant: s.TenantID.String(), SourceID: s.SourceID.String(), Revision: s.Revision, SourceType: s.SourceType, BackendLogicalID: s.BackendLogicalID, ScopeMapping: s.DataScopeMapping})
	current := map[string]collectionCheckpoint{}
	for _, c := range checkpoints {
		current[c.GVR] = c
	}
	for _, gvr := range required {
		c, ok := current[gvr.Key()]
		if !ok {
			continue
		}
		if out.LastObservedAt == nil || c.At.After(*out.LastObservedAt) {
			at := c.At
			out.LastObservedAt = &at
		}
		if c.Digest == digest && c.Kind != "legacy" && c.Kind != "stop" && !c.HasError && c.Connected && c.Continuous && c.Listed != nil && !c.Listed.After(c.At) && c.Probe != nil && !c.Probe.After(now.Add(time.Second)) && now.Sub(*c.Probe) <= 45*time.Second && !c.At.After(now.Add(time.Second)) && now.Sub(c.At) <= 30*time.Second {
			out.HealthyKinds++
		}
	}
	switch {
	case len(current) == 0:
		out.State, out.Reason = "pending", "current_revision_not_observed"
	case out.HealthyKinds == out.RequiredKinds:
		out.State, out.Reason = "observing", "current_core_kinds_observed"
	default:
		out.State, out.Reason = "degraded", "core_collection_proof_incomplete"
	}
	return out
}

func attachCollectionObservations(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, sources []SourceRegistration) error {
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return err
	}
	required := []string{}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		required = append(required, gvr.Key())
	}
	// One indexed latest-row lookup per required kind; never scan the retained history.
	rows, err := tx.Query(ctx, `SELECT s.source_id,c.gvr,c.source_scope_digest,c.checkpoint_kind,c.observed_at,c.last_list_at,c.last_probe_at,c.watch_connected,c.watch_continuous,c.has_error FROM platform.source_registrations s CROSS JOIN unnest($2::text[]) required(gvr) CROSS JOIN LATERAL (SELECT c.* FROM platform.resource_observation_coverage c WHERE c.tenant_id=s.tenant_id AND c.source_id=s.source_id AND c.source_revision=s.revision AND c.gvr=required.gvr ORDER BY c.observed_at DESC LIMIT 1) c WHERE s.tenant_id=$1 AND s.source_type='kubernetes'`, tenant, required)
	if err != nil {
		return err
	}
	samples := map[uuid.UUID][]collectionCheckpoint{}
	for rows.Next() {
		var id uuid.UUID
		var c collectionCheckpoint
		var digest *string
		if err = rows.Scan(&id, &c.GVR, &digest, &c.Kind, &c.At, &c.Listed, &c.Probe, &c.Connected, &c.Continuous, &c.HasError); err != nil {
			rows.Close()
			return err
		}
		if digest != nil {
			c.Digest = *digest
		}
		samples[id] = append(samples[id], c)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT cluster_id FROM platform.cluster_registrations WHERE tenant_id=$1 AND status='active'`, tenant)
	if err != nil {
		return err
	}
	active := map[uuid.UUID]bool{uuid.Nil: true}
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		active[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for i := range sources {
		sources[i].Collection = collectionObservation(sources[i], active[sources[i].ClusterID], now, samples[sources[i].SourceID])
	}
	if err := attachPermissionObservations(ctx, tx, tenant, sources, now); err != nil {
		return err
	}
	return attachCredentialObservations(ctx, tx, tenant.String(), sources, now)
}
