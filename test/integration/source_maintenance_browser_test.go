package integration

import (
	"encoding/pem"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/egress"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/source"
	"os"
	"testing"
	"time"
)

// Real native step-up, Foundation and SQL; source/backend connectivity is not
// fabricated by successful registration and remains pending without material.
func TestSourceMaintenanceNativeBrowser(t *testing.T) {
	output := os.Getenv("OPS_SOURCE_MAINTENANCE_BROWSER_OUTPUT")
	if output == "" {
		t.Skip("explicit source maintenance browser output required")
	}
	ctx, db, worker, b := sp05DatabaseTimed(t, 7*time.Minute)
	var database string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	dsn, err := databaseURLForDatabase(os.Getenv("SP03_TEST_DATABASE_URL"), database)
	if err != nil {
		t.Fatal(err)
	}
	api, err := pgxpool.NewWithConfig(ctx, runtimePoolConfig(t, ctx, db, dsn, "api_runtime_role"))
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	if _, err = db.ExecContext(ctx, `UPDATE platform.cluster_registrations SET api_endpoint_ref='openbao://browser/cluster/api',distribution='orbstack',actual_versions='{"kubernetes":"v1.35.6","extra":"v2.0.0"}',capabilities='{"kubernetes":true,"kubevirt":false,"logs":false}' WHERE tenant_id=$1 AND cluster_id=$2`, b.TenantID, b.ClusterID); err != nil {
		t.Fatal(err)
	}
	secret := "browser-only-external-source-password"
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "reader" || password != secret {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"result":[]}}`))
	}))
	defer backend.Close()
	allowed, _ := egress.AllowedCIDRs("127.0.0.1/32")
	connections := &source.ConnectionService{Pool: api, Sealer: modelconnection.SealerFromProtector(&fixtureModelProtector{}), Allowed: allowed}
	f := newNotificationFoundation(t, ctx, db, api, worker, b.TenantID, b.ClusterUID, connections)
	runBusinessServiceBrowser(t, f.client.handler, *f.admin, map[string]any{"password": f.password, "totpSecret": f.secret, "clusterUid": b.ClusterUID, "sourceEndpoint": backend.URL, "sourcePassword": secret, "sourceCA": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw}))}, output, "source-maintenance-browser.mjs")
	var revision, credential, history, created, disabled, rotated int
	var status, authRef string
	if err = db.QueryRowContext(ctx, `SELECT revision,credential_revision,status,auth_ref,(SELECT count(*) FROM platform.source_registration_revisions h WHERE h.tenant_id=s.tenant_id AND h.source_id=s.source_id),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.source_id AND a.event_type='source_registration.created'),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.source_id AND a.event_type='source_registration.updated'),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.source_id AND a.event_type='source_registration.credential_rotated') FROM platform.source_registrations s WHERE tenant_id=$1 AND instance_key='browser-new-k8s'`, b.TenantID).Scan(&revision, &credential, &status, &authRef, &history, &created, &disabled, &rotated); err != nil {
		t.Fatal(err)
	}
	if revision != 6 || credential != 2 || status != "active" || authRef != "openbao://browser/new-k8s-rotated" || history != 6 || created != 1 || rotated != 1 {
		t.Fatalf("source persistence revision=%d credential=%d status=%s history=%d created=%d updated=%d rotated=%d", revision, credential, status, history, created, disabled, rotated)
	}
	var clusterRevision int
	var version, extra string
	var virtual bool
	if err = db.QueryRowContext(ctx, `SELECT revision,actual_versions->>'kubernetes',actual_versions->>'extra',(capabilities->>'kubevirt')::boolean FROM platform.cluster_registrations WHERE tenant_id=$1 AND cluster_id=$2 AND cluster_uid=$3`, b.TenantID, b.ClusterID, b.ClusterUID).Scan(&clusterRevision, &version, &extra, &virtual); err != nil || clusterRevision != 2 || version != "v1.35.7" || extra != "v2.0.0" || virtual {
		t.Fatalf("cluster identity/metadata persistence: revision=%d version=%s extra=%s virtual=%v err=%v", clusterRevision, version, extra, virtual, err)
	}
	var materials, vmRevision, vmCredential int
	if err = db.QueryRowContext(ctx, `SELECT revision,credential_revision,(SELECT count(*) FROM platform.source_connection_materials m WHERE m.tenant_id=s.tenant_id AND m.source_id=s.source_id) FROM platform.source_registrations s WHERE tenant_id=$1 AND instance_key='browser-direct-vm'`, b.TenantID).Scan(&vmRevision, &vmCredential, &materials); err != nil || vmRevision != 2 || vmCredential != 2 || materials != 1 {
		t.Fatalf("browser connection persistence revision=%d credential=%d materials=%d err=%v", vmRevision, vmCredential, materials, err)
	}
	t.Log("real page/step-up/SQL: source revision=6 credential=2 history=6; cluster stable identity revision=2 preserves extra version and disabled virtualization")
}
