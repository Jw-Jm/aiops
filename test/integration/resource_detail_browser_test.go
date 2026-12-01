package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/configregistry"
	"ops-platform/internal/finding"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/identity"
	"ops-platform/internal/observability"
	"ops-platform/internal/resource"
)

// L06 through-check on the real detail page: ownership summary and drawer
// agree through the same backend projection, related findings/incidents are
// real reads bound to the canonical identity, workbench entries carry the
// identity, and a bare resource keeps honest empty states. Only the resource
// metadata envelope is a declared fixture, as in the ownership round.
func TestResourceDetailOwnershipBrowserAcceptance(t *testing.T) {
	output := os.Getenv("OPS_RESOURCE_DETAIL_BROWSER_OUTPUT")
	if output == "" {
		t.Skip("explicit browser acceptance output required")
	}
	ctx, db, worker, bound := sp05Database(t)
	defer worker.Close()
	var database string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	dsn, err := databaseURLForDatabase(os.Getenv("SP03_TEST_DATABASE_URL"), database)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, runtimePoolConfig(t, ctx, db, dsn, "api_runtime_role"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sessions, err := identity.NewSessionRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := auth.NewNativeAuthenticator(sessions, bound.TenantID, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	native, err := httpapi.NewNativeAuthHandlers(sessions, bound.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := observability.NewRuntime(ctx, "resource-detail-browser")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.NewFoundationHandlerWithNativeAuth(pool, authenticator, configregistry.Ed25519TrustStore{}, runtime, &httpapi.SP04Handlers{Pool: pool, SigningKey: signingKey, SP05: &httpapi.SP05Handlers{Pool: pool, Enabled: true}}, native)
	if err != nil {
		t.Fatal(err)
	}
	client := mfaClient{handler: handler, sessions: sessions}
	newAccount := func(role string, namespaces []string) (mfaSession, uuid.UUID) {
		id := uuid.New()
		login := "detail." + id.String()[:12]
		subject := "user:" + id.String()
		hash, err := identity.HashPassword("fixture-detail-browser-password")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.accounts(tenant_id,user_id,login_name,display_name,subject,status,password_state,must_change_password,account_revision,credential_version,authorization_version,session_version) VALUES($1,$2,$3,$4,$5,'active','active',false,1,1,1,1)`, bound.TenantID, id, login, "Detail owner", subject); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.credentials(tenant_id,user_id,credential_version,password_hash,status) VALUES($1,$2,1,$3,'active')`, bound.TenantID, id, hash); err != nil {
			t.Fatal(err)
		}
		scope, _ := json.Marshal(map[string]any{"clusterUids": []string{bound.ClusterUID}, "namespaces": namespaces})
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,$4,$5,1,'active')`, bound.TenantID, id, uuid.New(), role, scope); err != nil {
			t.Fatal(err)
		}
		session, _ := mfaLoginWithCookie(t, client, login, "fixture-detail-browser-password")
		return session, id
	}
	operator, _ := newAccount("operator", []string{"apps"})
	_, ownerID := newAccount("operator", []string{"apps"})
	seedResource := func(uid string) string {
		canonical := resource.CanonicalID{Domain: "k8s", Tenant: bound.TenantID.String(), Scope: bound.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: uid}.String()
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_entities(tenant_id,canonical_id,cluster_id,kind,namespace,name,metadata,observed_at) VALUES($1,$2,$3,'Pod','apps',$4,'{}',clock_timestamp())`, bound.TenantID, canonical, bound.ClusterID, "detail-"+uid[:8]); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_aliases(tenant_id,scope,alias_kind,alias_value,canonical_id,source_id,provenance) VALUES($1,$2,'uid',$3,$4,$5,'{}')`, bound.TenantID, bound.ClusterUID, uid, canonical, bound.SourceID); err != nil {
			t.Fatal(err)
		}
		return canonical
	}
	owned := seedResource("uid-detail-owned")
	bare := seedResource("uid-detail-bare")
	serviceBody := map[string]any{"clusterUid": bound.ClusterUID, "name": "贯通验收服务", "environment": "生产", "team": "平台组", "resourceCanonicalIds": []string{owned}, "responsibleUserIds": []string{ownerID.String()}}
	status, reply, msg := client.do(t, "POST", "/api/v1/business-services", serviceBody, &operator, uuid.NewString())
	if status != 201 {
		t.Fatalf("seed service=%d %s", status, msg)
	}
	serviceID := uuid.MustParse(mfaData(t, reply)["serviceId"].(string))
	now := time.Now().UTC()
	findingID := uuid.New()
	incidentID := uuid.New()
	envelope := finding.Envelope{SchemaVersion: "finding-envelope/v2", EventID: findingID.String(), IdempotencyKey: findingID.String(), ResourceCanonicalID: owned, Namespace: "apps", RuleID: "detail-fixture", RuleFamily: "fixture", NormalizedSymptom: "detail-fixture-symptom", OccurrenceID: findingID.String(), StartsAt: now.Add(-time.Minute), ObservedAt: now, TimeReliable: true, State: "firing", Severity: "warning", Payload: json.RawMessage(`{}`), EvidenceRefs: []string{}}
	if err := envelope.Validate(bound.TenantID.String(), bound.SourceID.String(), bound.ClusterUID); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := db.ExecContext(ctx, `INSERT INTO finding.records(tenant_id,finding_id,source_id,cluster_id,schema_version,event_id,payload,observed_at,resource_canonical_id,namespace,cluster_uid,lifecycle_state) VALUES($1,$2,$3,$4,'finding-envelope/v2',$5,$6,$7,$8,'apps',$9,'firing')`, bound.TenantID, findingID, bound.SourceID, bound.ClusterID, findingID.String(), raw, now, owned, bound.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,'apps',$4,$5,'fixture/v1')`, bound.TenantID, incidentID, owned, bound.ClusterUID, "sha256:"+strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO incident.finding_links(tenant_id,incident_id,finding_id) VALUES($1,$2,$3)`, bound.TenantID, incidentID, findingID); err != nil {
		t.Fatal(err)
	}
	runResourceDetailBrowser(t, handler, operator, map[string]any{
		"tenantId": bound.TenantID.String(), "clusterUid": bound.ClusterUID, "ownedId": owned, "bareId": bare,
		"findingSymptom": "detail-fixture-symptom", "incidentId": incidentID.String(),
		"serviceName": "贯通验收服务", "teamName": "平台组", "ownerName": "Detail owner",
	}, output)
	detailReadAcceptancePersistence(t, ctx, db, bound.TenantID, serviceID, findingID, incidentID)
}

func detailReadAcceptancePersistence(t *testing.T, ctx context.Context, db *sql.DB, tenant, serviceID uuid.UUID, findingID, incidentID uuid.UUID) {
	t.Helper()
	var serviceRevision, history, findings, incidents int
	err := db.QueryRowContext(ctx, `SELECT s.revision,(SELECT count(*) FROM platform.business_service_revisions h WHERE h.tenant_id=s.tenant_id AND h.service_id=s.service_id),(SELECT count(*) FROM finding.records f WHERE f.tenant_id=$2 AND f.finding_id=$4),(SELECT count(*) FROM incident.records i WHERE i.tenant_id=$2 AND i.incident_id=$5) FROM platform.business_services s WHERE tenant_id=$1 AND service_id=$3`, tenant, tenant, serviceID, findingID, incidentID).Scan(&serviceRevision, &history, &findings, &incidents)
	if err != nil || serviceRevision != 1 || history != 1 || findings != 1 || incidents != 1 {
		t.Fatalf("read-only detail round mutated state: revision=%d history=%d findings=%d incidents=%d: %v", serviceRevision, history, findings, incidents, err)
	}
	t.Log("detail round read-only: service revision=1 history=1 finding/incident rows unchanged")
}

func runResourceDetailBrowser(t *testing.T, foundation http.Handler, session mfaSession, config map[string]any, output string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", foundation)
	mux.HandleFunc("/runtime-config.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"auth":{"mode":"native"}}`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Join(root, "web", "dist", filepath.Clean("/"+r.URL.Path))
		if stat, e := os.Stat(name); e == nil && !stat.IsDir() {
			http.ServeFile(w, r, name)
			return
		}
		http.ServeFile(w, r, filepath.Join(root, "web", "dist", "index.html"))
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	config["origin"] = server.URL
	config["cookieName"] = session.cookie.Name
	config["cookieValue"] = session.cookie.Value
	config["output"] = output
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "browser.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("node", filepath.Join(root, "web", "tests", "v12", "resource-detail-browser.mjs"), path)
	command.Dir = root
	if out, e := command.CombinedOutput(); e != nil {
		t.Fatalf("resource detail browser: %v %s", e, out)
	}
}
