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
	"ops-platform/internal/httpapi"
	"ops-platform/internal/identity"
	"ops-platform/internal/observability"
)

// Real Foundation, native session and isolated PostgreSQL drive the source
// credential column and the rotate action. Seeded observation rows only stage
// display states; the rotation itself goes through the page and real API.
func TestSP04SourceCredentialBrowserAcceptance(t *testing.T) {
	output := os.Getenv("OPS_CREDENTIAL_BROWSER_OUTPUT")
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
	keyFile := filepath.Join(t.TempDir(), "mfa-secret.key")
	if err := os.WriteFile(keyFile, []byte(mfaTestKeyBase64), 0600); err != nil {
		t.Fatal(err)
	}
	sealer, err := identity.NewFileSecretSealer(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	mfaRepository, err := identity.NewMFARepository(sessions, sealer)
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
	native.MFA = mfaRepository
	nativeMFA, err := httpapi.NewNativeMFAHandlers(mfaRepository, sessions, bound.TenantID, pool)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := observability.NewRuntime(ctx, "credential-browser")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.NewFoundationHandlerWithNativeMFA(pool, authenticator, configregistry.Ed25519TrustStore{}, runtime, &httpapi.SP04Handlers{Pool: pool, SigningKey: signingKey, SP05: &httpapi.SP05Handlers{Pool: pool, Enabled: true}}, native, nativeMFA)
	if err != nil {
		t.Fatal(err)
	}
	client := mfaClient{handler: handler, sessions: sessions}
	const password = "fixture-credential-browser-password"
	id := uuid.New()
	login := "credential." + id.String()[:12]
	subject := "user:" + id.String()
	hash, err := identity.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO identity.accounts(tenant_id,user_id,login_name,display_name,subject,status,password_state,must_change_password,account_revision,credential_version,authorization_version,session_version) VALUES($1,$2,$3,'Credential operator',$4,'active','active',false,1,1,1,1)`, bound.TenantID, id, login, subject); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO identity.credentials(tenant_id,user_id,credential_version,password_hash,status) VALUES($1,$2,1,$3,'active')`, bound.TenantID, id, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,'platform_admin','{}'::jsonb,1,'active')`, bound.TenantID, id, uuid.New()); err != nil {
		t.Fatal(err)
	}
	session, _ := mfaLoginWithCookie(t, client, login, password)
	secret, _ := mfaEnrolFactor(t, client, &session, password)
	seed := func(instanceKey, authRef, state string, credentialRevision int64) uuid.UUID {
		t.Helper()
		sourceID := uuid.New()
		mapping, _ := json.Marshal(map[string]any{"nativeTenant": "account-" + instanceKey, "scopes": map[string][]string{"namespace": {"apps"}}})
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_registrations(tenant_id,source_id,cluster_id,source_type,instance_key,auth_ref,allowed_schemas,backend_logical_id,data_scope_mapping) VALUES($1,$2,$3,'victoriametrics',$4,$5,ARRAY['finding-envelope/v1'],$6,$7)`, bound.TenantID, sourceID, bound.ClusterID, instanceKey, authRef, "browser-"+instanceKey, mapping); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_registration_revisions(tenant_id,source_id,revision,auth_ref,credential_revision,status,scope,actor_subject) SELECT tenant_id,source_id,revision,auth_ref,credential_revision,status,jsonb_build_object('source_type',source_type,'instance_key',instance_key,'cluster_id',cluster_id,'allowed_schemas',allowed_schemas,'backend_logical_id',backend_logical_id,'data_scope_mapping',data_scope_mapping),'browser-seed' FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2`, bound.TenantID, sourceID); err != nil {
			t.Fatal(err)
		}
		if state != "" {
			reason := "credential_binding_matched"
			if state == "undeclared" {
				reason = "credential_binding_undeclared"
			} else if state == "unavailable" {
				reason = "credential_file_unreadable"
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_credential_observations(tenant_id,observation_id,source_id,source_revision,credential_revision,auth_ref,material_digest,state,reason,observed_at) VALUES($1,$2,$3,1,$4,$5,$6,$7,$8,clock_timestamp())`, bound.TenantID, uuid.New(), sourceID, credentialRevision, authRef, "sha256:"+strings.Repeat("a", 64), state, reason); err != nil {
				t.Fatal(err)
			}
		}
		return sourceID
	}
	browserSource := seed("browser-vm", "openbao://browser/sources/browser-vm", "verified", 1)
	seed("browser-legacy", "openbao://browser/sources/browser-legacy", "undeclared", 1)
	seed("browser-unreadable", "openbao://browser/sources/browser-unreadable", "unavailable", 1)
	runSourceCredentialBrowser(t, handler, session, map[string]any{
		"tenantId": bound.TenantID.String(), "clusterUid": bound.ClusterUID, "sourceId": browserSource.String(),
		"password": password, "totpSecret": secret, "rotatedRef": "openbao://browser/sources/browser-vm-rotated",
	}, output)
	rotateAcceptancePersistence(t, ctx, db, bound.TenantID, browserSource)
}

func rotateAcceptancePersistence(t *testing.T, ctx context.Context, db *sql.DB, tenant, sourceID uuid.UUID) {
	t.Helper()
	var authRef, status string
	var credential, revision int64
	var history, rotated int
	err := db.QueryRowContext(ctx, `SELECT auth_ref,credential_revision,status,revision,(SELECT count(*) FROM platform.source_registration_revisions r WHERE r.tenant_id=s.tenant_id AND r.source_id=s.source_id),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.source_id AND a.event_type='source_registration.credential_rotated') FROM platform.source_registrations s WHERE tenant_id=$1 AND source_id=$2`, tenant, sourceID).Scan(&authRef, &credential, &status, &revision, &history, &rotated)
	if err != nil || authRef != "openbao://browser/sources/browser-vm-rotated" || credential != 2 || revision != 2 || history != 2 || rotated != 1 {
		t.Fatalf("browser rotation persistence authRef=%s credential=%d revision=%d history=%d audit=%d: %v", authRef, credential, revision, history, rotated, err)
	}
	t.Log("browser rotation persistence: credential_revision=2 revision=2 immutable_history=2 rotated_audit=1")
}

func runSourceCredentialBrowser(t *testing.T, foundation http.Handler, session mfaSession, config map[string]any, output string) {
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
	command := exec.Command("node", filepath.Join(root, "web", "tests", "v12", "source-credential-browser.mjs"), path)
	command.Dir = root
	if out, e := command.CombinedOutput(); e != nil {
		t.Fatalf("credential browser: %v %s", e, out)
	}
}
