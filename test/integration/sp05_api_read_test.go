package integration

import (
	"encoding/json"
	"github.com/google/uuid"
	"net/http/httptest"
	"ops-platform/internal/auth"
	"ops-platform/internal/contract"
	"ops-platform/internal/finding"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/incident"
	"ops-platform/internal/resource"
	"strings"
	"testing"
)

func TestSP05APIListFiltersAndAllLinkedNamespaceAuthorization(t *testing.T) {
	ctx, db, pool, b := sp05Database(t)
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name,cluster_scopes,namespace_scopes) VALUES($1,$2,'read-operator','operator','[]',jsonb_build_array(jsonb_build_object('clusterId',$3::text,'namespace','apps')))`, b.TenantID, uuid.New(), b.ClusterID); err != nil {
		t.Fatal(err)
	}
	fs := finding.Service{Pool: pool}
	e := sp05Envelope(b, "warning", "o1")
	e.Namespace = "apps"
	e.ResourceCanonicalID = (resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: b.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: "pod-a"}).String()
	f, _, err := fs.Ingest(ctx, b, e)
	if err != nil {
		t.Fatal(err)
	}
	e.EventID, e.IdempotencyKey, e.OccurrenceID, e.Severity = "critical", "critical", "o2", "critical"
	if _, _, err = fs.Ingest(ctx, b, e); err != nil {
		t.Fatal(err)
	}
	if err = fs.RelayPass(ctx, b.TenantID, incident.Consume, 10); err != nil {
		t.Fatal(err)
	}
	h := httpapi.SP05Handlers{Pool: pool, Enabled: true}
	subject := "read-operator"
	request := func(path string) ([]json.RawMessage, int) {
		r := httptest.NewRequest("GET", path, nil).WithContext(auth.WithRequestContext(ctx, auth.RequestContext{TenantID: b.TenantID, Subject: subject, RequestID: uuid.NewString(), Roles: []auth.Role{auth.Operator}}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out struct{ Data json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var items []json.RawMessage
		if w.Code >= 400 {
			if err := contract.Validate("https://ops.local/schemas/error-envelope/v2", w.Body.Bytes()); err != nil {
				t.Errorf("SP05 error Contract: %v", err)
			}
		}
		if w.Code == 200 {
			schema := "https://ops.local/schemas/finding-page/v2"
			if strings.HasPrefix(path, "/api/v1/incidents") {
				schema = "https://ops.local/schemas/incident-page/v2"
			}
			isDetail := strings.Contains(strings.Split(path, "?")[0][len("/api/v1/"):], "/")
			if isDetail {
				schema = strings.Replace(schema, "-page/", "-success/", 1)
			} else if err := json.Unmarshal(out.Data, &items); err != nil {
				t.Fatal(err)
			}
			if err := contract.Validate(schema, w.Body.Bytes()); err != nil {
				t.Errorf("SP05 actual page Contract: %v", err)
			}

			var page map[string]json.RawMessage
			_ = json.Unmarshal(w.Body.Bytes(), &page)
			var meta map[string]json.RawMessage
			_ = json.Unmarshal(page["meta"], &meta)
			if v, exists := meta["nextCursor"]; exists && string(v) == "null" {
				t.Error("last/empty page violates string-only cursor Contract")
			}
		}
		return items, w.Code
	}
	items, status := request("/api/v1/findings?clusterUid=" + b.ClusterUID + "&severity=critical")
	if status != 200 || len(items) != 1 {
		t.Fatalf("severity filter count %d status %d", len(items), status)
	}
	var got finding.Finding
	if json.Unmarshal(items[0], &got) != nil || got.Severity != "critical" {
		t.Fatal("wrong severity")
	}
	items, status = request("/api/v1/findings?clusterUid=" + b.ClusterUID + "&sourceSystem=redfish")
	if status != 200 || len(items) != 0 {
		t.Fatal("source system filter ignored")
	}
	items, status = request("/api/v1/findings?clusterUid=" + b.ClusterUID + "&observedFrom=2026-10-03T00:00:00Z")
	if status != 200 || len(items) != 0 {
		t.Fatal("observation clock filter ignored")
	}
	_, status = request("/api/v1/findings?clusterUid=" + b.ClusterUID + "&observedFrom=invalid")
	if status != 400 {
		t.Fatal("invalid clock accepted")
	}
	var incidentID string
	if err = db.QueryRowContext(ctx, `SELECT incident_id FROM incident.finding_links WHERE finding_id=$1`, f.FindingID).Scan(&incidentID); err != nil {
		t.Fatal(err)
	}
	checkSummary := func(want string) {
		t.Helper()
		items, status := request("/api/v1/incidents?clusterUid=" + b.ClusterUID)
		if status != 200 {
			t.Fatalf("summary status %d", status)
		}
		for _, raw := range items {
			var item struct {
				IncidentID string `json:"incidentId"`
				Title      string `json:"title"`
				RCAStatus  string `json:"rcaStatus"`
				CreatedAt  string `json:"createdAt"`
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				t.Fatal(err)
			}
			if item.IncidentID != incidentID {
				continue
			}
			if item.Title != e.NormalizedSymptom || item.CreatedAt == "" || item.RCAStatus != want {
				t.Fatalf("summary projection: %+v, expected RCA %s", item, want)
			}
			return
		}
		t.Fatal("summary incident missing")
	}
	checkSummary("unresolved")
	// Seed frozen revisions to verify disclosure, not to simulate engine quality.
	for index, namespace := range []string{"apps", "restricted"} {
		revision := index + 1
		manifest := map[string]any{"graph": map[string]any{"nodes": []any{map[string]any{"canonicalId": e.ResourceCanonicalID, "namespace": namespace}}}}
		input, _ := json.Marshal(manifest)
		result, _ := json.Marshal(map[string]any{"inputManifest": manifest, "result": map[string]any{"status": "probable"}})
		if _, err = db.ExecContext(ctx, `INSERT INTO incident.rca_revisions(tenant_id,incident_id,revision,evaluation_key,input_digest,base_incident_revision,recipe_digest,actor,source,provenance,input_manifest,result,superseded) VALUES($1,$2,$3,$4,'test',1,'test','test','manual','{}',$5,$6,false)`, b.TenantID, incidentID, revision, uuid.NewString(), input, result); err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, `UPDATE incident.records SET current_rca_revision=$1 WHERE tenant_id=$2 AND incident_id=$3`, revision, b.TenantID, incidentID); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			checkSummary("probable")
		} else {
			checkSummary("unverified")
		}
	}
	// Validate the successful detail as an object before exercising denial.
	if _, status = request("/api/v1/findings/" + f.FindingID); status != 200 {
		t.Fatalf("finding detail status %d", status)
	}
	if _, status = request("/api/v1/incidents/" + incidentID); status != 200 {
		t.Fatalf("incident detail status %d", status)
	}
	// Model a merged incident whose primary remains in apps, but a linked
	// Finding belongs to a namespace outside this operator's grant.
	if _, err = db.ExecContext(ctx, `UPDATE finding.records SET namespace='restricted',payload=jsonb_set(payload,'{namespace}','"restricted"') WHERE finding_id=$1`, f.FindingID); err != nil {
		t.Fatal(err)
	}
	items, status = request("/api/v1/incidents?clusterUid=" + b.ClusterUID)
	if status != 200 || len(items) != 0 {
		t.Fatalf("linked namespace leaked list %d status %d", len(items), status)
	}
	for _, suffix := range []string{"", "/timeline", "/evidence", "/follow-ups", "/rca", "/rca/revisions"} {
		_, status = request("/api/v1/incidents/" + incidentID + suffix)
		if status != 403 {
			t.Fatalf("linked namespace leaked %s: status %d", suffix, status)
		}
	}
	if _, status = request("/api/v1/findings/" + f.FindingID); status != 403 {
		t.Fatalf("restricted finding detail status %d", status)
	}
	// Whole-cluster grants deliberately include namespaced resources. List and
	// detail must agree, including when linked Findings span namespaces.
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name,cluster_scopes,namespace_scopes) VALUES($1,$2,'cluster-reader','operator',jsonb_build_array($3::text),'[]')`, b.TenantID, uuid.New(), b.ClusterID); err != nil {
		t.Fatal(err)
	}
	subject = "cluster-reader"
	for _, kind := range []string{"findings", "incidents"} {
		items, status = request("/api/v1/" + kind + "?clusterUid=" + b.ClusterUID)
		if status != 200 || len(items) == 0 {
			t.Fatalf("cluster grant %s list: count %d status %d", kind, len(items), status)
		}
	}
	if _, status = request("/api/v1/incidents/" + incidentID); status != 200 {
		t.Fatalf("cluster grant detail status %d", status)
	}
	// Removing the grant must deny both list and detail on the next request.
	if _, err = db.ExecContext(ctx, `DELETE FROM platform.role_bindings WHERE tenant_id=$1 AND subject=$2`, b.TenantID, subject); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/incidents?clusterUid=" + b.ClusterUID, "/api/v1/incidents/" + incidentID} {
		if _, status = request(path); status != 403 {
			t.Fatalf("revoked grant status %d", status)
		}
	}
}
