package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/resource"
)

type managedProbePool struct{ tx *managedProbeTx }

func (p managedProbePool) Begin(context.Context) (pgx.Tx, error) { return p.tx, nil }

type managedProbeTx struct {
	pgx.Tx
	found bool
	b     evidence.Binding
}

func (t *managedProbeTx) Commit(context.Context) error   { return nil }
func (t *managedProbeTx) Rollback(context.Context) error { return nil }
func (t *managedProbeTx) QueryRow(_ context.Context, query string, args ...any) pgx.Row {
	return projectionReuseRow(func(dest ...any) error {
		if strings.Contains(query, "set_config") {
			*dest[0].(*string) = args[0].(string)
			return nil
		}
		prefix := (resource.CanonicalID{Domain: "k8s", Tenant: t.b.Tenant, Scope: "cluster", APIGroup: "core", Kind: "Pod"}).Prefix()
		if args[0] != t.b.Tenant || args[1] != prefix || !strings.Contains(query, "namespace=ANY($3)") || !strings.Contains(query, "deleted_at IS NULL") || !strings.Contains(query, "observed_at>") {
			return errors.New("scope/identity/freshness fence omitted")
		}
		if !t.found {
			return pgx.ErrNoRows
		}
		*dest[0].(*string) = prefix + "actual-observed-uid"
		*dest[1].(*string) = "apps"
		return nil
	})
}
func TestManagedSourceProbeUsesObservedScopedUIDAndFreshWindow(t *testing.T) {
	b := evidence.Binding{Tenant: "11111111-1111-4111-8111-111111111111", SourceType: "victoriametrics", ScopeMapping: datascope.Mapping{Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps"}}}}
	tx := &managedProbeTx{b: b, found: true}
	pool := managedProbePool{tx}
	for _, kind := range []string{"victoriametrics", "victorialogs", "deepflow"} {
		b.SourceType = kind
		q, err := managedSourceProbe(t.Context(), pool, b)
		if err != nil || q.ResourceCanonicalID == "" || q.Namespace != "apps" || q.Scope.Tenant != b.Tenant || q.To.Sub(q.From) != time.Minute || time.Since(q.To) > time.Second || q.Limit != 1 {
			t.Fatal("probe lost bounds", q, err)
		}
	}
	tx.found = false
	if _, err := managedSourceProbe(t.Context(), pool, b); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("missing native UID invented", err)
	}
	b.ScopeMapping.Scopes["cluster"] = []string{"cluster", "other"}
	if _, err := managedSourceProbe(t.Context(), pool, b); err == nil {
		t.Fatal("ambiguous cluster allowed")
	}
}
