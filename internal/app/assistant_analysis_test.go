package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"ops-platform/internal/analytics"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
)

func TestVictoriaSelectionDistinguishesInvalidMissingAndAmbiguous(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	binding := evidence.Binding{Tenant: "tenant", SourceID: "source", SourceType: "victoriametrics", Revision: 1, Endpoint: "http://source.invalid", ScopeMapping: datascope.Mapping{RequiredLabels: map[string]string{"tenant": "tenant"}, Scopes: map[string][]string{"cluster": {"cluster"}, "namespace": {"apps"}}}}
	proof := analytics.Qualification{DatasetID: "metrics.pod-restarts", Operation: "trend", SourceRevision: 1, BindingDigest: evidence.BindingScopeDigest(binding), EvidenceDigest: graph.ScopeDigest("fixture"), CollectorVersion: "fixture", VerifiedUntil: now.Add(time.Hour), CoverageFrom: now.Add(-time.Hour), CoverageTo: now, MaxWindowSeconds: 3600}
	adapter, err := analytics.NewVictoria(binding, http.DefaultClient, func(context.Context, evidence.Binding) error { return nil }, []analytics.Qualification{proof})
	if err != nil {
		t.Fatal(err)
	}
	scope := analytics.Binding{Subject: "operator", Grant: graph.Scope{Tenant: "tenant", Cluster: "cluster", Namespaces: []string{"apps"}, AuthorizationRevision: "revision"}}
	intent := analytics.QueryIntent{SchemaVersion: "query-intent/v1", DatasetID: proof.DatasetID, Operation: "trend", Metrics: []string{"restart_increase"}, Dimensions: []string{"time"}, Filters: []analytics.Filter{}, Sort: []analytics.Sort{}, Limit: 6, StepSeconds: 120, TimeRange: &analytics.QueryTimeRange{From: now.Add(-10 * time.Minute), To: now, Timezone: "UTC"}}
	adapters := map[string]*analytics.Victoria{"first": adapter}
	if selected, _, err := selectVictoriaAnalysis(adapters, intent, scope); err != nil || selected != adapter {
		t.Fatalf("valid plan: %v", err)
	}
	invalid := intent
	invalid.Limit = 5
	if _, _, err := selectVictoriaAnalysis(adapters, invalid, scope); !errors.Is(err, analytics.ErrInvalid) {
		t.Fatalf("six endpoints with limit five is invalid, not unavailable: %v", err)
	}
	if _, _, err := selectVictoriaAnalysis(nil, intent, scope); !errors.Is(err, analytics.ErrSource) {
		t.Fatalf("missing source: %v", err)
	}
	uncovered := intent
	window := *intent.TimeRange
	window.From = now.Add(-2 * time.Hour)
	uncovered.TimeRange = &window
	uncovered.StepSeconds = 300
	uncovered.Limit = 25
	if _, _, err := selectVictoriaAnalysis(adapters, uncovered, scope); !errors.Is(err, analytics.ErrSource) {
		t.Fatalf("unqualified window: %v", err)
	}
	adapters["second"] = adapter
	if _, _, err := selectVictoriaAnalysis(adapters, intent, scope); !errors.Is(err, errAmbiguousVictoria) {
		t.Fatalf("ambiguous source: %v", err)
	}
}
