package integration

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"ops-platform/internal/auth"
	"ops-platform/internal/contract"
	"ops-platform/internal/httpapi"
)

// Real native sessions and restricted API SQL role; no legacy grant mirrors.
func TestNativeSP05ReadScopeAndCursorIsolation(t *testing.T) {
	f := newNativeJobFixture(t)
	seed := f.newIncident(t)
	cluster := f.newAccountWithRole(t, "operator", `{"clusterUids":["`+f.clusterUID+`"],"namespaces":[]}`)
	limited := f.newAccount(t, `"other"`)
	other := f.newAccountWithRole(t, "operator", `{"clusterUids":["`+f.clusterUID+`"],"namespaces":[]}`)
	f.clearLegacyBindings(t)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.SP05Handlers{Pool: f.apiPool, Enabled: true, GraphAPI: &httpapi.SP04Handlers{SigningKey: key}}
	read := func(a nativeJobAccount, tenant uuid.UUID, path string, want int, schema string) []byte {
		t.Helper()
		actor := auth.RequestContext{TenantID: tenant, Subject: a.subject, Roles: []auth.Role{auth.Operator}, RequestID: "native-sp05-read"}
		r := httptest.NewRequest("GET", path, nil).WithContext(auth.WithRequestContext(a.ctx, actor))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s status=%d want=%d body=%s", path, w.Code, want, w.Body.String())
		}
		if want >= 400 {
			schema = "error-envelope"
		}
		if err := contract.Validate("https://ops.local/schemas/"+schema+"/v2", w.Body.Bytes()); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return w.Body.Bytes()
	}
	list := "/api/v1/findings?clusterUid=" + f.clusterUID + "&limit=1"
	first := read(cluster, f.tenantID, list, 200, "finding-page")
	var page struct {
		Data []json.RawMessage
		Meta struct {
			NextCursor string `json:"nextCursor"`
		}
	}
	if err := json.Unmarshal(first, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Meta.NextCursor == "" {
		t.Fatal("expected a signed next page for two namespaced findings")
	}
	next := list + "&cursor=" + url.QueryEscape(page.Meta.NextCursor)
	second := read(cluster, f.tenantID, next, 200, "finding-page")
	var nextPage struct{ Data []json.RawMessage }
	if err := json.Unmarshal(second, &nextPage); err != nil {
		t.Fatal(err)
	}
	if len(nextPage.Data) != 1 || string(nextPage.Data[0]) == string(page.Data[0]) {
		t.Fatal("cursor lost or repeated finding")
	}
	read(other, f.tenantID, next, 409, "")
	read(cluster, f.tenantID, next+"&severity=critical", 409, "")
	read(cluster, f.tenantID, "/api/v1/findings?clusterUid=foreign-cluster", 403, "")
	for _, kind := range []string{"findings", "incidents"} {
		raw := read(limited, f.tenantID, "/api/v1/"+kind+"?clusterUid="+f.clusterUID, 200, map[string]string{"findings": "finding-page", "incidents": "incident-page"}[kind])
		var out struct{ Data []json.RawMessage }
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Data) != 0 {
			t.Fatal("namespace restriction leaked list rows")
		}
	}
	detail := "/api/v1/incidents/" + seed.IncidentID.String()
	read(cluster, f.tenantID, detail, 200, "incident-success")
	read(cluster, f.tenantID, "/api/v1/findings/"+seed.Findings[0].String(), 200, "finding-success")
	for _, suffix := range []string{"", "/timeline", "/evidence", "/follow-ups", "/rca", "/rca/revisions"} {
		read(limited, f.tenantID, detail+suffix, 403, "")
	}
	read(cluster, uuid.New(), detail, 404, "")
	if _, err := f.db.ExecContext(f.ctx, `UPDATE identity.role_grants SET status='revoked',revoked_at=clock_timestamp(),revoked_reason='SP05 read regression' WHERE tenant_id=$1 AND user_id=$2`, f.tenantID, cluster.userID); err != nil {
		t.Fatal(err)
	}
	read(cluster, f.tenantID, next, 403, "")
	read(cluster, f.tenantID, detail, 403, "")
}
