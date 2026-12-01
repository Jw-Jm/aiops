package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
)

// A managed connection uses an actually observed identity as its canary. An
// empty backend or an unknown identity stays unverified and is retried.
func managedSourceProbe(ctx context.Context, pool persistence.TxBeginner, b evidence.Binding) (evidence.Query, error) {
	q := evidence.Query{Limit: 1, To: time.Now().UTC()}
	q.From = q.To.Add(-time.Minute)
	if len(b.ScopeMapping.Scopes["cluster"]) != 1 {
		return q, evidence.ErrScopeUnverified
	}
	q.Scope = graph.Scope{Tenant: b.Tenant, Cluster: b.ScopeMapping.Scopes["cluster"][0], Namespaces: b.ScopeMapping.Scopes["namespace"], AuthorizationRevision: "source-isolation-probe"}
	switch b.SourceType {
	case "victoriametrics":
		q.Template = "pod-phase/v1"
	case "victorialogs":
		q.Template = "resource-logs/v1"
	case "deepflow":
		q.Template = "GetResourceNetworkHealth"
	default:
		return q, evidence.ErrScopeUnverified
	}
	prefix := (resource.CanonicalID{Domain: "k8s", Tenant: b.Tenant, Scope: q.Scope.Cluster, APIGroup: "core", Kind: "Pod"}).Prefix()
	tenant, err := uuid.Parse(b.Tenant)
	if err != nil {
		return q, evidence.ErrScopeUnverified
	}
	err = persistence.WithTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT canonical_id,namespace FROM platform.resource_entities WHERE tenant_id=$1 AND left(canonical_id,length($2))=$2 AND kind='Pod' AND namespace=ANY($3) AND deleted_at IS NULL AND observed_at>clock_timestamp()-interval '5 minutes' ORDER BY observed_at DESC,canonical_id LIMIT 1`, b.Tenant, prefix, q.Scope.Namespaces).Scan(&q.ResourceCanonicalID, &q.Namespace)
	})
	return q, err
}
