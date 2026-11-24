package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"ops-platform/internal/graph"
	"testing"
)

func TestMetricRequestRejectsRawQueriesAndNonMetricOperations(t *testing.T) {
	valid := map[string]any{"canonicalId": "pod", "intent": map[string]any{"schemaVersion": "query-intent/v1", "datasetId": "metrics.pod-memory", "operation": "trend", "metrics": []string{"memory_bytes"}, "dimensions": []string{"time"}, "filters": []any{}, "sort": []any{}, "limit": 20, "stepSeconds": 60, "timeRange": map[string]any{"from": "2026-11-03T00:00:00Z", "to": "2026-11-03T00:01:00Z", "timezone": "UTC"}}}
	raw, _ := json.Marshal(valid)
	if _, err := decodeMetricRequest(raw); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"promql", "dataset", "operation", "trailing"} {
		var q map[string]any
		json.Unmarshal(raw, &q)
		switch change {
		case "promql":
			q["query"] = "arbitrary"
		case "dataset":
			q["intent"].(map[string]any)["datasetId"] = "logs.records"
		case "operation":
			q["intent"].(map[string]any)["operation"] = "samples"
		}
		b, _ := json.Marshal(q)
		if change == "trailing" {
			b = append(b, []byte("{}")...)
		}
		if _, err := decodeMetricRequest(b); err == nil {
			t.Fatal("accepted unsafe request", change)
		}
	}
}
func TestMetricsRequiresNativeSessionBeforeUsingOwner(t *testing.T) {
	h := SP04Handlers{}
	w := httptest.NewRecorder()
	h.serveMetrics(w, httptest.NewRequest("GET", "/api/v1/metrics/capabilities?clusterUid=cluster", nil))
	if w.Code != 403 {
		t.Fatalf("native proof guard: %d", w.Code)
	}
}

func TestMetricSelectionUsesAuthoritativeNamespaceWithoutExpandingGrant(t *testing.T) {
	canonical := "k8s+v1://tenant/cluster/core/Pod/11111111-1111-4111-8111-111111111111"
	grant := graph.Scope{Tenant: "tenant", Cluster: "cluster", Namespaces: []string{"apps", "system"}, AuthorizationRevision: "revision"}
	got, err := metricResourceScope(grant, canonical, "apps")
	if err != nil || len(got.Namespaces) != 1 || got.Namespaces[0] != "apps" || len(got.Resources) != 1 || got.Resources[0] != canonical {
		t.Fatalf("scope was not narrowed: %+v %v", got, err)
	}
	if len(grant.Namespaces) != 2 {
		t.Fatal("original grant mutated")
	}
	for _, ns := range []string{"outside", ""} {
		if _, err := metricResourceScope(grant, canonical, ns); err == nil {
			t.Fatal("outside namespace accepted")
		}
	}
	grant.Resources = []string{"another-resource"}
	if _, err := metricResourceScope(grant, canonical, "apps"); err == nil {
		t.Fatal("resource restriction bypassed")
	}
	grant.Resources = nil
	grant.Namespaces = nil
	grant.ClusterScoped = true
	if got, err := metricResourceScope(grant, canonical, "apps"); err != nil || got.ClusterScoped || len(got.Namespaces) != 1 {
		t.Fatalf("cluster grant must narrow to selected Pod: %+v %v", got, err)
	}
}
