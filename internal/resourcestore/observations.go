package resourcestore

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
)

// HistoryProjection is deliberately narrower than the live graph projection:
// no labels, annotations, credentials, command text or arbitrary event messages.
func HistoryProjection(o unstructured.Unstructured) map[string]any {
	out := map[string]any{"kind": o.GetKind(), "uid": string(o.GetUID()), "name": o.GetName(), "namespace": o.GetNamespace()}
	for _, path := range [][]string{{"status", "phase"}, {"status", "conditions"}, {"status", "containerStatuses"}, {"status", "initContainerStatuses"}, {"spec", "containers"}, {"spec", "initContainers"}, {"spec", "template", "spec", "containers"}, {"spec", "template", "spec", "initContainers"}, {"spec", "nodeName"}, {"spec", "volumeName"}, {"spec", "storageClassName"}, {"spec", "replicas"}, {"spec", "unschedulable"}, {"spec", "volumes"}, {"spec", "claimRef"}, {"spec", "csi", "driver"}, {"involvedObject"}, {"regarding"}, {"reason"}, {"type"}, {"reportingComponent"}, {"count"}} {
		if value, ok, _ := unstructured.NestedFieldCopy(o.Object, path...); ok {
			_ = unstructured.SetNestedField(out, value, path...)
		}
	}
	owners := []any{}
	for _, ref := range o.GetOwnerReferences() {
		owners = append(owners, map[string]any{"apiVersion": ref.APIVersion, "kind": ref.Kind, "uid": string(ref.UID), "name": ref.Name})
	}
	out["owners"] = owners
	return out
}

func (r Repository) observe(ctx context.Context, tenant, source, canonical string, o unstructured.Unstructured, state kubernetes.GVRState) error {
	at, err := time.Parse(time.RFC3339Nano, o.GetAnnotations()["ops.internal/observed-at"])
	if err != nil {
		return resource.ErrIdentity
	}
	coverage := "coverage_gap"
	if state.WatchContinuous && state.LastError == "" {
		coverage = "continuous_watch"
	} else if state.LastWatchEventAt.IsZero() {
		coverage = "initial_list"
	}
	var eventAt *time.Time
	if o.GetKind() == "Event" {
		for _, key := range []string{"eventTime", "lastTimestamp", "firstTimestamp"} {
			value, _, _ := unstructured.NestedString(o.Object, key)
			if parsed, e := time.Parse(time.RFC3339Nano, value); e == nil && !parsed.After(at) {
				eventAt = &parsed
				break
			}
		}
	}
	return persistence.WithTenantTx(ctx, r.Pool, uuid.MustParse(tenant), func(tx pgx.Tx) error {
		var revision int64
		var mapping []byte
		var sourceType, backend string
		if err := tx.QueryRow(ctx, `SELECT revision,data_scope_mapping,source_type,backend_logical_id FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2 AND status='active'`, tenant, source).Scan(&revision, &mapping, &sourceType, &backend); err != nil {
			return err
		}
		var scopeMapping datascope.Mapping
		if json.Unmarshal(mapping, &scopeMapping) != nil {
			return resource.ErrIdentity
		}
		scope := evidence.BindingScopeDigest(evidence.Binding{Tenant: tenant, SourceID: source, SourceType: sourceType, BackendLogicalID: backend, Revision: revision, ScopeMapping: scopeMapping})
		if r.ExpectedRevision > 0 && revision != r.ExpectedRevision {
			return resource.ErrIdentity
		}
		var valid bool
		if tx.QueryRow(ctx, `SELECT platform.sp05_lock_evidence_source($1,$2,$3)`, tenant, source, revision).Scan(&valid) != nil || !valid {
			return resource.ErrIdentity
		}
		projection := HistoryProjection(o)
		relations, relationsComplete, err := observedRelations(ctx, tx, tenant, canonical, source, o, at)
		if err != nil {
			return err
		}
		projection["relations"] = relations
		projection["relationsComplete"] = relationsComplete
		projection["relationRuleVersion"] = "native-history/v1"
		encoded, err := json.Marshal(projection)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO platform.resource_observations(tenant_id,observation_id,canonical_id,namespace,source_id,source_revision,source_scope_digest,resource_version,observed_at,event_at,coverage,projection,retain_until) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT(tenant_id,source_id,source_revision,canonical_id,resource_version) DO NOTHING`, tenant, uuid.Must(uuid.NewV7()), canonical, o.GetNamespace(), source, revision, scope, o.GetResourceVersion(), at, eventAt, coverage, encoded, at.Add(30*24*time.Hour))
		return err
	})
}

// Freeze only native relations whose exact target UID is already known at
// observation time. A later current lookup never fills a historical gap.
func observedRelations(ctx context.Context, tx pgx.Tx, tenant, canonical, source string, o unstructured.Unstructured, at time.Time) ([]resource.Relation, bool, error) {
	out := []resource.Relation{}
	complete := true
	type endpoint struct{ kind, namespace, name, uid, group, relation string }
	candidates := []endpoint{}
	for _, owner := range o.GetOwnerReferences() {
		group := "core"
		if strings.Contains(owner.APIVersion, "/") {
			group = strings.SplitN(owner.APIVersion, "/", 2)[0]
		}
		candidates = append(candidates, endpoint{owner.Kind, o.GetNamespace(), owner.Name, string(owner.UID), group, "owned_by"})
	}
	if node, _, _ := unstructured.NestedString(o.Object, "spec", "nodeName"); node != "" {
		candidates = append(candidates, endpoint{"Node", "", node, "", "core", "scheduled_on"})
	}
	volumes, _, _ := unstructured.NestedSlice(o.Object, "spec", "volumes")
	for _, raw := range volumes {
		m, _ := raw.(map[string]any)
		pvc, _ := m["persistentVolumeClaim"].(map[string]any)
		name, _ := pvc["claimName"].(string)
		if name != "" {
			candidates = append(candidates, endpoint{"PersistentVolumeClaim", o.GetNamespace(), name, "", "core", "uses"})
		}
	}
	if volume, _, _ := unstructured.NestedString(o.Object, "spec", "volumeName"); volume != "" {
		candidates = append(candidates, endpoint{"PersistentVolume", "", volume, "", "core", "bound_to"})
	}
	anchor, _ := resource.ParseCanonicalID(canonical)
	// The cluster of the anchor is the cluster of the relation. It is resolved
	// from the cluster registration, so a same-named object of another cluster
	// can never be a candidate.
	var anchorCluster uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT cluster_id FROM platform.cluster_registrations WHERE tenant_id=$1 AND cluster_uid=$2`, tenant, anchor.Scope).Scan(&anchorCluster); err != nil {
		return nil, false, err
	}
	for _, c := range candidates {
		// The candidate is looked up by its exact identity: the anchor's cluster
		// and the API group of the endpoint are part of the query, so a same-named
		// object of another cluster or another API group can never consume the
		// uniqueness budget. When the endpoint carries a UID, the identity is
		// exact: a deleted and recreated object has another UID and is never
		// linked.
		var rows pgx.Rows
		var err error
		if c.uid != "" {
			exact := resource.CanonicalID{Domain: anchor.Domain, Tenant: anchor.Tenant, Scope: anchor.Scope, APIGroup: c.group, Kind: c.kind, StableID: c.uid}.String()
			rows, err = tx.Query(ctx, `SELECT canonical_id FROM platform.resource_entities WHERE tenant_id=$1 AND cluster_id=$2 AND canonical_id=$3 AND deleted_at IS NULL AND observed_at<=$4`, tenant, anchorCluster, exact, at)
		} else {
			// The prefix is compared literally: a scope that contains a wildcard
			// character is part of the identity, never a pattern.
			prefix := resource.CanonicalID{Domain: anchor.Domain, Tenant: anchor.Tenant, Scope: anchor.Scope, APIGroup: c.group, Kind: c.kind}.Prefix()
			rows, err = tx.Query(ctx, `SELECT canonical_id FROM platform.resource_entities WHERE tenant_id=$1 AND cluster_id=$2 AND left(canonical_id,length($3))=$3 AND kind=$4 AND namespace=$5 AND name=$6 AND deleted_at IS NULL AND observed_at<=$7 ORDER BY canonical_id LIMIT 2`, tenant, anchorCluster, prefix, c.kind, c.namespace, c.name, at)
		}
		if err != nil {
			return nil, false, err
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, false, err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, false, err
		}
		if len(ids) != 1 {
			complete = false
			continue
		}
		parsed, err := resource.ParseCanonicalID(ids[0])
		if err != nil || parsed.Scope != anchor.Scope || parsed.APIGroup != c.group {
			complete = false
			continue
		}
		if c.uid != "" && parsed.StableID != c.uid {
			complete = false
			continue
		}
		out = append(out, resource.Relation{From: canonical, To: ids[0], Kind: c.relation, ObservedAt: at, ValidFrom: at, Confidence: 1, Provenance: resource.Provenance{SourceRegistrationID: source, RuleVersion: "native-history/v1", ObservedAt: at}})
	}
	return out, complete, nil
}

func (r Repository) ObserveCoverage(ctx context.Context, tenant, source string, gvr kubernetes.GVR, state kubernetes.GVRState) error {
	return persistence.WithTenantTx(ctx, r.Pool, uuid.MustParse(tenant), func(tx pgx.Tx) error {
		if r.CoverageKind == "stop" {
			// Closing an already recorded collector is negative evidence, even
			// after its source revision is disabled. It can never attest coverage.
			if r.CollectorID == uuid.Nil {
				return resource.ErrIdentity
			}
			result, err := tx.Exec(ctx, `INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,watch_connected,watch_continuous,has_error,collector_id,source_scope_digest,checkpoint_kind)
			 SELECT tenant_id,source_id,source_revision,gvr,false,false,true,collector_id,source_scope_digest,'stop'
			 FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND source_revision=$3 AND collector_id=$4 AND gvr=$5 AND checkpoint_kind IN('state','heartbeat') ORDER BY observed_at DESC LIMIT 1`, tenant, source, r.ExpectedRevision, r.CollectorID, gvr.Key())
			if err != nil {
				return err
			}
			if result.RowsAffected() != 1 {
				return resource.ErrIdentity
			}
			return nil
		}
		var valid bool
		if tx.QueryRow(ctx, `SELECT platform.sp05_lock_evidence_source($1,$2,$3)`, tenant, source, r.ExpectedRevision).Scan(&valid) != nil || !valid {
			return resource.ErrIdentity
		}
		var listed *time.Time
		if !state.LastListCompletedAt.IsZero() {
			listed = &state.LastListCompletedAt
		}
		if _, err := tx.Exec(ctx, `INSERT INTO platform.history_recording_origins(tenant_id) VALUES($1) ON CONFLICT(tenant_id) DO NOTHING`, tenant); err != nil {
			return err
		}
		var raw []byte
		var typ, backend string
		if err := tx.QueryRow(ctx, `SELECT source_type,backend_logical_id,data_scope_mapping FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2 AND revision=$3 AND status='active'`, tenant, source, r.ExpectedRevision).Scan(&typ, &backend, &raw); err != nil {
			return err
		}
		var mapping datascope.Mapping
		if json.Unmarshal(raw, &mapping) != nil || typ != "kubernetes" || (r.BackendLogicalID != "" && r.BackendLogicalID != backend) {
			return resource.ErrIdentity
		}
		digest := evidence.BindingScopeDigest(evidence.Binding{Tenant: tenant, SourceID: source, Revision: r.ExpectedRevision, SourceType: typ, BackendLogicalID: backend, ScopeMapping: mapping})
		kind := r.CoverageKind
		var collector *uuid.UUID
		if r.CollectorID == uuid.Nil {
			kind = "legacy"
		} else {
			collector = &r.CollectorID
			if kind == "" {
				kind = "state"
			}
		}
		var probe *time.Time
		if !state.LastConnectivityProbeAt.IsZero() {
			probe = &state.LastConnectivityProbeAt
		}
		unhealthy := state.LastError != "" || probe == nil || time.Since(*probe) > 45*time.Second || probe.After(time.Now().Add(time.Second)) || state.ProjectionQueueLag > 60*time.Second
		_, err := tx.Exec(ctx, `INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,last_list_at,watch_connected,watch_continuous,has_error,collector_id,source_scope_digest,last_probe_at,checkpoint_kind) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, tenant, source, r.ExpectedRevision, gvr.Key(), listed, state.WatchConnected, state.WatchContinuous, unhealthy, collector, digest, probe, kind)
		return err
	})
}
