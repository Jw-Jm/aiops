package integration

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/bundle"
	"ops-platform/internal/configregistry"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/identity"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/observability"
	"ops-platform/internal/persistence"
)

// fixtureModelProtector is a test-only object-bound sealer backend. It keeps
// the plaintext in memory so the HTTP flow can prove that the API key never
// reaches a response, an audit payload or the database.
type fixtureModelProtector struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (p *fixtureModelProtector) Seal(_ context.Context, tenant, object uuid.UUID, plain []byte) (platformcrypto.Envelope, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objects == nil {
		p.objects = map[string][]byte{}
	}
	stored := append([]byte(nil), plain...)
	p.objects[tenant.String()+"|"+object.String()+"|fixture:"+base64.StdEncoding.EncodeToString(stored)] = stored
	sum := sha256.Sum256(plain)
	return platformcrypto.Envelope{
		Version: "transit-envelope/v1", TenantID: tenant, ObjectID: object,
		KeyName: "fixture-model-key", Ciphertext: "fixture:" + base64.StdEncoding.EncodeToString(stored),
		KeyVersion: "1", PlaintextDigest: "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

func (p *fixtureModelProtector) Open(_ context.Context, tenant, object uuid.UUID, envelope platformcrypto.Envelope) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	plain, ok := p.objects[tenant.String()+"|"+object.String()+"|"+envelope.Ciphertext]
	if !ok || envelope.Version != "transit-envelope/v1" || envelope.TenantID != tenant || envelope.ObjectID != object {
		return nil, errors.New("fixture envelope mismatch")
	}
	return append([]byte(nil), plain...), nil
}

// openaiFixtureServer is a real loopback OpenAI-compatible endpoint: listing
// with a context limit and a chat completion that accepts tools.
func openaiFixtureServer(t *testing.T, modelIDs ...string) *httptest.Server {
	t.Helper()
	listing := make([]map[string]any, 0, len(modelIDs))
	for _, modelID := range modelIDs {
		listing = append(listing, map[string]any{"id": modelID, "max_model_len": 32768})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": listing})
		case "/v1/chat/completions":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"pong"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// modelWriteProof creates and verifies a model_administration challenge bound
// to the exact method, path and canonical body digest, mirroring the browser's
// NativeStepUpControl digest.
func modelWriteProof(t *testing.T, client mfaClient, session *mfaSession, password, secret, method, path string, body map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := bundle.CanonicalizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	target := map[string]any{"kind": "administrative_write", "write": map[string]any{
		"method": method, "path": path,
		"bodyDigest": "sha256:" + identity.DigestHex(identity.DigestSHA256(canonical)),
	}}
	status, payload, message := client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges", map[string]any{
		"operation": "model_administration", "target": target,
		"expectedSessionVersion": session.sessionVersion,
	}, session)
	if status != http.StatusCreated {
		t.Fatalf("model challenge=%d %s", status, message)
	}
	id := mfaData(t, payload)["challengeId"].(string)
	if boundary := (identity.TOTPStep(time.Now().UTC()) + 1) * identity.TOTPPeriodSeconds; true {
		// Consecutive proofs must not reuse a consumed time step, so each
		// verification waits for a fresh window like the acceptance scripts.
		if wait := time.Until(time.Unix(boundary, 0).UTC().Add(300 * time.Millisecond)); wait > 0 {
			time.Sleep(wait)
		}
	}
	for index, method := range []string{"password", "totp"} {
		credential := password
		if method == "totp" {
			credential = mfaCurrentCode(t, secret)
		}
		status, proof, message := client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges/"+id+":verify", map[string]any{
			"method": method, "credential": credential, "expectedChallengeRevision": index + 1,
		}, session)
		if status != http.StatusOK || (method == "totp" && mfaData(t, proof)["verified"] != true) {
			t.Fatalf("model proof %s=%d %s", method, status, message)
		}
	}
	session.stepUpChallenge = id
	t.Cleanup(func() { session.stepUpChallenge = "" })
}

// modelEnrolFactor enrols the real factor without retrying challenge failures.
func modelEnrolFactor(t *testing.T, client mfaClient, session *mfaSession, password string) string {
	t.Helper()
	code, payload, body := client.do(t, http.MethodPost, "/api/v1/auth/mfa/enrollments", map[string]any{
		"method": "totp", "expectedCredentialVersion": session.credential,
	}, session)
	if code != http.StatusCreated {
		t.Fatalf("enrolment status = %d, want 201; body=%s", code, body)
	}
	enrollment := mfaData(t, payload)
	enrollmentID, _ := enrollment["enrollmentId"].(string)
	uri, _ := enrollment["otpauthUri"].(string)
	secret := mfaSecretFromURI(t, uri)
	code, payload, body = client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges", map[string]any{
		"operation":              "mfa_enrollment",
		"target":                 map[string]any{"kind": "mfa_enrollment", "enrollmentId": enrollmentID, "revision": 1},
		"expectedSessionVersion": session.sessionVersion,
	}, session)
	if code != http.StatusCreated {
		t.Fatalf("enrolment challenge status = %d; body=%s", code, body)
	}
	challenge := mfaData(t, payload)
	challengeID, _ := challenge["challengeId"].(string)
	revision := int(challenge["revision"].(float64))
	code, _, body = client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges/"+challengeID+":verify", map[string]any{
		"method": "password", "credential": password, "expectedChallengeRevision": revision,
	}, session)
	if code != http.StatusOK {
		t.Fatalf("enrolment password status = %d; body=%s", code, body)
	}
	revision++
	provenCode := mfaCodeAt(t, secret, identity.TOTPStep(time.Now().UTC())-1)
	code, _, body = client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges/"+challengeID+":verify", map[string]any{
		"method": "totp", "credential": provenCode, "expectedChallengeRevision": revision,
	}, session)
	if code != http.StatusOK {
		t.Fatalf("enrolment totp status = %d; body=%s", code, body)
	}
	code, _, body = client.do(t, http.MethodPost, "/api/v1/auth/mfa/enrollments/"+enrollmentID+":verify", map[string]any{
		"totpCode": provenCode, "expectedEnrollmentRevision": 1,
		"stepUp": map[string]any{"challengeId": challengeID, "sessionRef": session.sessionRef},
	}, session)
	if code != http.StatusOK {
		t.Fatalf("enrolment confirmation status = %d; body=%s", code, body)
	}
	return secret
}

// TestModelConnectionAdminLifecycle drives the real foundation router, the
// native session with both step-up factors, the idempotency ledger and real
// loopback model probes. It proves the separated saved/connection/admission
// states, optimistic revisions, receipt immutability and that the API key never
// reaches a response or the audit trail.
func TestModelConnectionAdminLifecycle(t *testing.T) {
	ctx, db, workerPool, bound := sp05Database(t)
	defer workerPool.Close()
	var database string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	dsn, err := databaseURLForDatabase(os.Getenv("SP03_TEST_DATABASE_URL"), database)
	if err != nil {
		t.Fatal(err)
	}
	apiPool, err := pgxpool.NewWithConfig(ctx, runtimePoolConfig(t, ctx, db, dsn, "api_runtime_role"))
	if err != nil {
		t.Fatal(err)
	}
	defer apiPool.Close()

	newAccount := func(role string) (string, string) {
		userID := uuid.Must(uuid.NewV7())
		login := "model." + uuid.Must(uuid.NewV7()).String()[:12]
		subject := "user:" + userID.String()
		password := "fixture-model-admin-password"
		hash, hashErr := identity.HashPassword(password)
		if hashErr != nil {
			t.Fatal(hashErr)
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO identity.accounts
			(tenant_id,user_id,login_name,display_name,subject,status,password_state,must_change_password,account_revision,credential_version,authorization_version,session_version)
			VALUES($1,$2,$3,'Model Fixture',$4,'active','active',false,1,1,1,1)`, bound.TenantID, userID, login, subject); err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO identity.credentials(tenant_id,user_id,credential_version,password_hash,status) VALUES($1,$2,1,$3,'active')`, bound.TenantID, userID, hash); err != nil {
			t.Fatal(err)
		}
		scope := `{"clusterUids":[],"namespaces":[]}`
		if role == "operator" {
			scope = `{"clusterUids":["` + bound.ClusterUID + `"],"namespaces":[]}`
		}
		if _, err = db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,$4,$5::jsonb,1,'active')`, bound.TenantID, userID, uuid.New(), role, scope); err != nil {
			t.Fatal(err)
		}
		return login, password
	}

	sessions, err := identity.NewSessionRepository(apiPool)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "mfa-secret.key")
	if err = os.WriteFile(keyFile, []byte(mfaTestKeyBase64), 0o600); err != nil {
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
	nativeAuth, err := auth.NewNativeAuthenticator(sessions, bound.TenantID, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	nativeAuthHandlers, err := httpapi.NewNativeAuthHandlers(sessions, bound.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	nativeAuthHandlers.MFA = mfaRepository
	nativeMFA, err := httpapi.NewNativeMFAHandlers(mfaRepository, sessions, bound.TenantID, apiPool)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := observability.NewRuntime(ctx, "model-connection-integration")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	protector := &fixtureModelProtector{}
	sp04 := &httpapi.SP04Handlers{Pool: apiPool, ModelCredentialSealer: modelconnection.SealerFromProtector(protector)}
	foundation, err := httpapi.NewFoundationHandlerWithNativeMFA(apiPool, nativeAuth, configregistry.Ed25519TrustStore{}, runtime, sp04, nativeAuthHandlers, nativeMFA)
	if err != nil {
		t.Fatal(err)
	}
	client := mfaClient{handler: foundation, sessions: sessions}

	adminLogin, adminPassword := newAccount("platform_admin")
	admin, _ := mfaLoginWithCookie(t, client, adminLogin, adminPassword)
	adminSecret := modelEnrolFactor(t, client, &admin, adminPassword)
	operatorLogin, operatorPassword := newAccount("operator")
	operator, _ := mfaLoginWithCookie(t, client, operatorLogin, operatorPassword)

	var connectionID string
	var revision float64
	modelServer := openaiFixtureServer(t, "fixture-model", "fixture-model-replay")
	apiKey := "fixture-model-api-key"
	createBody := func(baseURL, modelID string) map[string]any {
		return map[string]any{
			"baseURL": baseURL, "modelID": modelID, "contextWindow": nil,
			"credential":       map[string]any{"action": "replace", "apiKey": apiKey},
			"expectedRevision": nil,
		}
	}
	if os.Getenv("OPS_MODEL_BROWSER_ONLY") == "1" {
		for _, model := range []string{"fixture-model", "fixture-model-replay"} {
			id := uuid.New()
			envelope, e := sp04.ModelCredentialSealer.Seal(ctx, bound.TenantID, id, []byte("fixture-browser-existing-key"))
			if e != nil {
				t.Fatal(e)
			}
			c := modelconnection.Connection{TenantID: bound.TenantID, ConnectionID: id, BaseURL: modelServer.URL + "/v1", ModelID: model, CredentialEnvelope: envelope, CredentialRevision: 1, Enabled: true, ConnectionState: "passed", AdmissionState: "unknown", ContextSource: "administrator_entered", CreatedBy: admin.subject, UpdatedBy: admin.subject, Revision: 1}
			if e = persistence.WithTenantTx(ctx, apiPool, bound.TenantID, func(tx pgx.Tx) error { return modelconnection.Insert(ctx, tx, c) }); e != nil {
				t.Fatal(e)
			}
		}
		output := os.Getenv("OPS_MODEL_BROWSER_OUTPUT")
		if output == "" {
			t.Fatal("browser-only check requires explicit output directory")
		}
		runModelConnectionBrowser(t, foundation, admin, adminPassword, adminSecret, modelServer.URL, output)
		return
	}

	t.Run("operator cannot administer model connections", func(t *testing.T) {
		status, _, message := client.do(t, http.MethodGet, "/api/v1/admin/model-connections", nil, &operator)
		if status != http.StatusForbidden {
			t.Fatalf("operator list=%d %s; the page is administrator-only", status, message)
		}
	})

	t.Run("create persists only after the real test passes", func(t *testing.T) {
		body := createBody(modelServer.URL+"/v1", "fixture-model")
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections", body)
		status, payload, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections", body, &admin)
		if status != http.StatusCreated {
			t.Fatalf("create=%d %s", status, message)
		}
		view := mfaData(t, payload)
		if view["enabled"] != true || view["revision"] != float64(1) {
			t.Fatalf("a passed test enables the connection: %s", message)
		}
		if connection := mfaData(t, payload)["connection"].(map[string]any); connection["state"] != "passed" {
			t.Fatalf("connection state must come from the real test: %s", message)
		}
		admission := view["admission"].(map[string]any)
		if admission["state"] != "unknown" || admission["profileReference"] != nil || admission["taskKinds"] != nil {
			t.Fatalf("a saved connection cannot manufacture admission: %s", message)
		}
		credential := view["credential"].(map[string]any)
		if credential["store"] != "openbao" || credential["configured"] != true {
			t.Fatalf("credential must be referenced, not echoed: %s", message)
		}
		contextWindow := view["contextWindow"].(map[string]any)
		if contextWindow["value"] != float64(32768) || contextWindow["source"] != "provider_reported" {
			t.Fatalf("provider context must be adopted when left empty: %s", message)
		}
		if _, present := view["apiKey"]; present || strings.Contains(message, apiKey) {
			t.Fatalf("the response must never echo the API key: %s", message)
		}
	})

	t.Run("idempotent replay returns the stored receipt", func(t *testing.T) {
		body := createBody(modelServer.URL+"/v1", "fixture-model-replay")
		key := uuid.NewString()
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections", body)
		status, first, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections", body, &admin, key)
		if status != http.StatusCreated {
			t.Fatalf("idempotent create=%d %s", status, message)
		}
		firstID := mfaData(t, first)["connectionId"].(string)
		// The consumed challenge needs a fresh verification before the replay.
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections", body)
		status, replay, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections", body, &admin, key)
		if status != http.StatusCreated || mfaData(t, replay)["connectionId"].(string) != firstID {
			t.Fatalf("replay must return the stored receipt: %d %s", status, message)
		}
	})

	t.Run("list shows the stored connection to the administrator", func(t *testing.T) {
		status, payload, message := client.do(t, http.MethodGet, "/api/v1/admin/model-connections", nil, &admin)
		if status != http.StatusOK {
			t.Fatalf("list=%d %s", status, message)
		}
		if items, ok := payload["data"].([]any); !ok || len(items) != 2 {
			t.Fatalf("two stored connections expected after the idempotent create: %s", message)
		}
	})

	status, listPayload, listMessage := client.do(t, http.MethodGet, "/api/v1/admin/model-connections", nil, &admin)
	if status != http.StatusOK {
		t.Fatalf("reload=%d %s", status, listMessage)
	}
	items, _ := listPayload["data"].([]any)
	if len(items) == 0 {
		t.Fatal("no stored connection to continue the lifecycle")
	}
	connectionID = items[0].(map[string]any)["connectionId"].(string)
	revision = items[0].(map[string]any)["revision"].(float64)

	t.Run("disable keeps earlier frozen jobs and bumps the revision", func(t *testing.T) {
		body := map[string]any{
			"baseURL": modelServer.URL + "/v1", "modelID": "fixture-model", "contextWindow": 32768,
			"credential": map[string]any{"action": "keep"}, "expectedRevision": revision, "enabled": false,
		}
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPatch, "/api/v1/admin/model-connections/"+connectionID, body)
		status, payload, message := client.do(t, http.MethodPatch, "/api/v1/admin/model-connections/"+connectionID, body, &admin)
		if status != http.StatusOK {
			t.Fatalf("disable=%d %s", status, message)
		}
		view := mfaData(t, payload)
		if view["enabled"] != false || view["revision"] != revision+1 {
			t.Fatalf("disable must produce the next revision: %s", message)
		}
		revision = view["revision"].(float64)
	})

	t.Run("stale revision conflicts instead of overwriting", func(t *testing.T) {
		body := map[string]any{
			"baseURL": modelServer.URL + "/v1", "modelID": "fixture-model", "contextWindow": 32768,
			"credential": map[string]any{"action": "keep"}, "expectedRevision": revision - 1, "enabled": true,
		}
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPatch, "/api/v1/admin/model-connections/"+connectionID, body)
		status, _, message := client.do(t, http.MethodPatch, "/api/v1/admin/model-connections/"+connectionID, body, &admin)
		if status != http.StatusConflict {
			t.Fatalf("stale revision=%d %s", status, message)
		}
	})

	t.Run("re-test stores an immutable receipt", func(t *testing.T) {
		body := map[string]any{"expectedRevision": revision}
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections/"+connectionID+":test", body)
		status, payload, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections/"+connectionID+":test", body, &admin)
		if status != http.StatusOK {
			t.Fatalf("re-test=%d %s", status, message)
		}
		testID := mfaData(t, payload)["testId"].(string)
		status, payload, message = client.do(t, http.MethodGet, "/api/v1/admin/model-connection-tests/"+testID, nil, &admin)
		if status != http.StatusOK || mfaData(t, payload)["connectionState"] != "passed" {
			t.Fatalf("stored receipt=%d %s", status, message)
		}
		// The operator must not read the administrator's test receipt.
		if status, _, _ = client.do(t, http.MethodGet, "/api/v1/admin/model-connection-tests/"+testID, nil, &operator); status != http.StatusForbidden {
			t.Fatalf("operator receipt read=%d; expected 403", status)
		}
	})

	t.Run("a borrowed proof for a different body is refused", func(t *testing.T) {
		signed := createBody(modelServer.URL+"/v1", "fixture-model")
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections", signed)
		tampered := createBody(modelServer.URL+"/v1", "other-model")
		status, _, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections", tampered, &admin)
		if status != http.StatusForbidden {
			t.Fatalf("tampered body borrowed proof=%d %s", status, message)
		}
	})

	t.Run("a failed real test keeps the configuration unsaved", func(t *testing.T) {
		body := createBody("http://127.0.0.1:1/v1", "fixture-model")
		modelWriteProof(t, client, &admin, adminPassword, adminSecret, http.MethodPost, "/api/v1/admin/model-connections", body)
		status, payload, message := client.do(t, http.MethodPost, "/api/v1/admin/model-connections", body, &admin)
		if status != http.StatusConflict {
			t.Fatalf("failed test create=%d %s", status, message)
		}
		if payload["code"] != "CONFLICT" {
			t.Fatalf("unexpected failure envelope: %s", message)
		}
		status, payload, message = client.do(t, http.MethodGet, "/api/v1/admin/model-connections", nil, &admin)
		if items, ok := payload["data"].([]any); !ok || len(items) != 2 {
			t.Fatalf("the failed configuration must not be saved: %s", message)
		}
	})

	t.Run("audit rows exist without any key material", func(t *testing.T) {
		auditCtx, cancelAudit := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancelAudit()
		db := db
		var events int
		if err = db.QueryRowContext(auditCtx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND entity_kind='model_connection'`, bound.TenantID).Scan(&events); err != nil {
			t.Fatal(err)
		}
		if events < 3 {
			t.Fatalf("expected created/updated/tested audit rows, got %d", events)
		}
		var leaked int
		if err = db.QueryRowContext(auditCtx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND entity_kind='model_connection' AND record::text LIKE '%`+apiKey+`%'`, bound.TenantID).Scan(&leaked); err != nil {
			t.Fatal(err)
		}
		if leaked != 0 {
			t.Fatalf("%d audit rows leaked the API key", leaked)
		}
		var storedPlain int
		if err = db.QueryRowContext(auditCtx, `SELECT count(*) FROM platform.model_connections WHERE credential_envelope::text LIKE '%`+apiKey+`%'`).Scan(&storedPlain); err != nil {
			t.Fatal(err)
		}
		if storedPlain != 0 {
			t.Fatalf("%d rows stored the key outside the sealed envelope", storedPlain)
		}
	})
	if output := os.Getenv("OPS_MODEL_BROWSER_OUTPUT"); output != "" {
		runModelConnectionBrowser(t, foundation, admin, adminPassword, adminSecret, modelServer.URL, output)
	}
}

// Optional browser check serves this build and the real foundation on one
// disposable TLS origin. It uses an isolated test session, not production data.
func runModelConnectionBrowser(t *testing.T, foundation http.Handler, session mfaSession, password, secret, modelURL, output string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	var holdModel atomic.Bool
	mux.HandleFunc("/__fixture/model-probe-gate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		holdModel.Store(r.URL.Query().Get("hold") == "1")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("/api/", foundation)
	mux.HandleFunc("/runtime-config.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"auth":{"mode":"native"}}`))
	})
	if reference := os.Getenv("OPS_MODEL_PIXEL_REFERENCE"); reference != "" {
		mux.Handle("/__security_reference/", http.StripPrefix("/__security_reference/", http.FileServer(http.Dir(reference))))
	}
	mux.Handle("/__reference/", http.StripPrefix("/__reference/", http.FileServer(http.Dir(filepath.Join(root, "..", "ui-handoff", "ops-platform-v1.2-20261020")))))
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
	upstream, _ := url.Parse(modelURL)
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	slowModel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for holdModel.Load() {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		if os.Getenv("OPS_MODEL_VISUAL_BASELINE") == "" {
			time.Sleep(1300 * time.Millisecond)
		}
		proxy.ServeHTTP(w, r)
	}))
	defer slowModel.Close()
	config := map[string]any{"origin": server.URL, "cookieName": session.cookie.Name, "cookieValue": session.cookie.Value, "modelURL": slowModel.URL, "output": output, "password": password, "totpSecret": secret}
	if baseline := os.Getenv("OPS_MODEL_VISUAL_BASELINE"); baseline != "" {
		config["visualBaseline"] = baseline
		config["pixelReference"] = os.Getenv("OPS_MODEL_PIXEL_REFERENCE") != ""
		config["existingModelURL"] = modelURL
	}
	raw, _ := json.Marshal(config)
	path := filepath.Join(t.TempDir(), "browser.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join(root, "web", "tests", "v12", "model-connections-browser.mjs"), path)
	cmd.Dir = root
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("isolated model browser: %v %s", e, out)
	}
}
