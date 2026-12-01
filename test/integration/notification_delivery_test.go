package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/source"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/bundle"
	"ops-platform/internal/configregistry"
	"ops-platform/internal/finding"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/identity"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/notification"
	"ops-platform/internal/observability"
	"ops-platform/internal/resource"
)

// Real registry/audit/delivery SQL and the real dispatcher pass; the receiver
// is an explicit isolated TLS endpoint, never a real person or vendor.
func TestNotificationRoutingControlledTestAndReceipts(t *testing.T) {
	ctx, db, workerPool, bound := sp05DatabaseTimed(t, 8*time.Minute)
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
	// Isolated receivers: one healthy, one failing, one that hangs past the
	// client timeout so the outcome stays honestly unknown.
	var received sync.Map
	ok := isolatedReceiver(t, &received, func(w http.ResponseWriter) { w.WriteHeader(200) })
	failing := isolatedReceiver(t, &received, func(w http.ResponseWriter) { w.WriteHeader(500) })
	var hang struct {
		sync.Mutex
		hang bool
	}
	hang.hang = true
	hanging := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hang.Lock()
		defer hang.Unlock()
		if hang.hang {
			time.Sleep(30 * time.Second)
			return
		}
		w.WriteHeader(200)
	}))
	defer hanging.Close()
	receiverCertificate(t, hanging)

	foundation := newNotificationFoundation(t, ctx, db, apiPool, workerPool, bound.TenantID, bound.ClusterUID)
	client := foundation.client
	admin := foundation.admin
	writeProof := func(method, path string, body map[string]any) {
		t.Helper()
		digestInput := []byte{}
		if body != nil {
			raw, _ := json.Marshal(body)
			canonical, err := bundle.CanonicalizeJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			digestInput = canonical
		}
		target := map[string]any{"kind": "administrative_write", "write": map[string]any{"method": method, "path": path, "bodyDigest": "sha256:" + identity.DigestHex(identity.DigestSHA256(digestInput))}}
		status, challenge, message := client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges", map[string]any{"operation": "notification_administration", "target": target, "expectedSessionVersion": admin.sessionVersion}, admin)
		if status != 201 {
			t.Fatalf("notification challenge=%d %s", status, message)
		}
		id := mfaData(t, challenge)["challengeId"].(string)
		// Consecutive proofs must not reuse a consumed TOTP step, so each
		// verification waits for a fresh window like the acceptance scripts.
		if boundary := (identity.TOTPStep(time.Now().UTC()) + 1) * identity.TOTPPeriodSeconds; true {
			if wait := time.Until(time.Unix(boundary, 0).UTC().Add(300 * time.Millisecond)); wait > 0 {
				time.Sleep(wait)
			}
		}
		for i, method2 := range []string{"password", "totp"} {
			credential := foundation.password
			if method2 == "totp" {
				credential = mfaCurrentCode(t, foundation.secret)
			}
			status, proof, message := client.do(t, http.MethodPost, "/api/v1/auth/step-up-challenges/"+id+":verify", map[string]any{"method": method2, "credential": credential, "expectedChallengeRevision": i + 1}, admin)
			if status != 200 || (method2 == "totp" && mfaData(t, proof)["verified"] != true) {
				t.Fatalf("notification proof %s=%d %s", method2, status, message)
			}
		}
		admin.stepUpChallenge = id
	}
	// Ownership: a real business service owning one canonical resource.
	owned := resource.CanonicalID{Domain: "k8s", Tenant: bound.TenantID.String(), Scope: bound.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: "uid-notify-owned"}.String()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_entities(tenant_id,canonical_id,cluster_id,kind,namespace,name,metadata,observed_at) VALUES($1,$2,$3,'Pod','apps','notify-owned','{}',clock_timestamp())`, bound.TenantID, owned, bound.ClusterID); err != nil {
		t.Fatal(err)
	}
	serviceBody := map[string]any{"clusterUid": bound.ClusterUID, "name": "通知验收服务", "environment": "生产", "team": "平台组", "resourceCanonicalIds": []string{owned}, "responsibleUserIds": []string{foundation.ownerID.String()}}
	status, reply, message := client.do(t, http.MethodPost, "/api/v1/business-services", serviceBody, &foundation.operator, uuid.NewString())
	if status != 201 {
		t.Fatalf("service create=%d %s", status, message)
	}
	serviceID := mfaData(t, reply)["serviceId"].(string)

	writeProof(http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "隔离接收端", "endpoint": ok.URL + "/hook"})
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "隔离接收端", "endpoint": ok.URL + "/hook"}, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("channel create=%d %s", status, message)
	}
	channelOK := mfaData(t, reply)["channelId"].(string)
	writeProof(http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "故障接收端", "endpoint": failing.URL + "/hook"})
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "故障接收端", "endpoint": failing.URL + "/hook"}, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("failing channel create=%d %s", status, message)
	}
	channelFailing := mfaData(t, reply)["channelId"].(string)
	writeProof(http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "超时接收端", "endpoint": hanging.URL + "/hook"})
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "超时接收端", "endpoint": hanging.URL + "/hook"}, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("hanging channel create=%d %s", status, message)
	}
	channelHanging := mfaData(t, reply)["channelId"].(string)
	writeProof(http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "范围外接收端", "endpoint": "https://192.0.2.10/hook"})
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels", map[string]any{"name": "范围外接收端", "endpoint": "https://192.0.2.10/hook"}, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("outside channel create=%d %s", status, message)
	}
	channelOutside := mfaData(t, reply)["channelId"].(string)

	routeBody := func(channel string) map[string]any {
		return map[string]any{"serviceId": serviceID, "channelId": channel, "severity": []string{"warning", "critical"}}
	}
	for _, channel := range []string{channelOK, channelFailing, channelHanging} {
		writeProof(http.MethodPost, "/api/v1/admin/notification-routes", routeBody(channel))
		status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-routes", routeBody(channel), admin, uuid.NewString())
		if status != 201 {
			t.Fatalf("route create=%d %s", status, message)
		}
	}
	// The receiver payload proves routing targets the current ownership.
	incident := seedNotifiableIncident(t, ctx, db, bound.TenantID, bound.ClusterUID, owned)
	if err := foundation.dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
		t.Fatal(err)
	}
	if err := foundation.dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
		t.Fatal(err)
	}
	var deliveries int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2 AND kind='incident_open'`, bound.TenantID, incident).Scan(&deliveries); err != nil || deliveries != 3 {
		t.Fatalf("expected exactly one receipt per route, got %d: %v", deliveries, err)
	}
	var delivered, failedState, unknown int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE state='delivered'),count(*) FILTER(WHERE state='failed' AND response_status=500),count(*) FILTER(WHERE state='unknown') FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, incident).Scan(&delivered, &failedState, &unknown); err != nil || delivered != 1 || failedState != 1 || unknown != 1 {
		t.Fatalf("receipt states delivered=%d failed=%d unknown=%d: %v", delivered, failedState, unknown, err)
	}
	var routed bool
	received.Range(func(_, value any) bool {
		payload := value.(string)
		if strings.Contains(payload, owned) && strings.Contains(payload, `"severity":"warning"`) && strings.Contains(payload, incident.String()) {
			routed = true
		}
		return true
	})
	if !routed {
		t.Fatal("no isolated-receiver payload showed ownership-scoped routing")
	}
	// A route enabled later still delivers the existing incident (per-route backlog).
	writeProof(http.MethodPost, "/api/v1/admin/notification-routes", map[string]any{"serviceId": serviceID, "channelId": channelOutside, "severity": []string{"warning"}})
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-routes", map[string]any{"serviceId": serviceID, "channelId": channelOutside, "severity": []string{"warning"}}, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("late route create=%d %s", status, message)
	}
	if err := foundation.dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
		t.Fatal(err)
	}
	var lateRoute int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_deliveries d JOIN platform.notification_routes r ON r.tenant_id=d.tenant_id AND r.route_id=d.route_id WHERE d.tenant_id=$1 AND d.incident_id=$2 AND d.kind='incident_open' AND r.severity=ARRAY['warning']::text[]`, bound.TenantID, incident).Scan(&lateRoute); err != nil || lateRoute != 1 {
		t.Fatalf("late critical-only route did not deliver the existing incident: %d %v", lateRoute, err)
	}
	// The original warning routes are not re-dispatched by that pass.
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2 AND kind='incident_open'`, bound.TenantID, incident).Scan(&deliveries); err != nil || deliveries != 4 {
		t.Fatalf("unexpected receipt count after late route: %d %v", deliveries, err)
	}

	// The hanging receiver now answers; retry must confirm the unknown outcome.
	hang.Lock()
	hang.hang = false
	hang.Unlock()
	var unknownID string
	if err := db.QueryRowContext(ctx, `SELECT delivery_id::text FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2 AND state='unknown'`, bound.TenantID, incident).Scan(&unknownID); err != nil {
		t.Fatal(err)
	}
	writeProof(http.MethodPost, "/api/v1/admin/notification-deliveries/"+unknownID+":retry", nil)
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-deliveries/"+unknownID+":retry", nil, admin, uuid.NewString())
	if status != 200 || mfaData(t, reply)["state"] != "delivered" || mfaData(t, reply)["attempt"].(float64) != 2 {
		t.Fatalf("retry=%d %s", status, message)
	}
	// Controlled test against the isolated receiver records its own receipt.
	writeProof(http.MethodPost, "/api/v1/admin/notification-channels/"+channelOK+":test", nil)
	controlledKey := uuid.NewString()
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels/"+channelOK+":test", nil, admin, controlledKey)
	if status != 200 || mfaData(t, reply)["kind"] != "controlled_test" || mfaData(t, reply)["state"] != "delivered" {
		t.Fatalf("controlled test=%d %s", status, message)
	}
	firstReceipt := mfaData(t, reply)["deliveryId"]
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels/"+channelOK+":test", nil, admin, controlledKey)
	if status != 200 || mfaData(t, reply)["deliveryId"] != firstReceipt {
		t.Fatalf("controlled test key replay=%d %s", status, message)
	}
	// Egress outside the allow list fails closed without any network call.
	writeProof(http.MethodPost, "/api/v1/admin/notification-channels/"+channelOutside+":test", nil)
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels/"+channelOutside+":test", nil, admin, uuid.NewString())
	if status != 200 || mfaData(t, reply)["state"] != "failed" || !strings.Contains(message, "allowed egress") {
		t.Fatalf("outside channel test=%d %s", status, message)
	}
	// Secrets never echo: channel lists expose only digests.
	status, _, message = client.do(t, http.MethodGet, "/api/v1/admin/notification-channels", nil, admin)
	if status != 200 || strings.Contains(message, ok.URL) || strings.Contains(message, "192.0.2.10") || !strings.Contains(message, "endpointDigest") {
		t.Fatalf("channel list echoed an endpoint: %d %s", status, message)
	}
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type IN('notification_channel.created','notification_channel.tested','notification_delivery.retried')`, bound.TenantID).Scan(&audits); err != nil || audits < 6 {
		t.Fatalf("notification audit rows=%d: %v", audits, err)
	}
	t.Log("notification loop: routed by current ownership; isolated receiver; delivered/failed/unknown honest; retry confirmed; controlled test receipt; egress denied; no duplicate dispatch; no endpoint echo")
}

func isolatedReceiver(t *testing.T, received *sync.Map, respond func(http.ResponseWriter)) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(raw)
		received.Store(uuid.NewString(), string(raw))
		respond(w)
	}))
	t.Cleanup(server.Close)
	receiverCertificate(t, server)
	return server
}

// receiverRoots trusts only the certificates of receivers created in this
// test; production delivery keeps full system verification.
var receiverCertificates sync.Map

func receiverCertificate(t *testing.T, server *httptest.Server) {
	t.Helper()
	receiverCertificates.Store(server.URL, server.Certificate().Raw)
}

func receiverRoots(t *testing.T) *x509.CertPool {
	t.Helper()
	pool := x509.NewCertPool()
	receiverCertificates.Range(func(_, value any) bool {
		if !pool.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: value.([]byte)})) {
			t.Fatal("receiver certificate could not be trusted")
		}
		return true
	})
	return pool
}

func tenantsFromPool(t *testing.T, ctx context.Context, pool *pgxpool.Pool) func(context.Context) ([]uuid.UUID, error) {
	return func(ctx context.Context) ([]uuid.UUID, error) {
		rows, err := pool.Query(ctx, `SELECT tenant_id FROM platform.tenants ORDER BY tenant_id`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var list []uuid.UUID
		for rows.Next() {
			var tenant uuid.UUID
			if err := rows.Scan(&tenant); err != nil {
				return nil, err
			}
			list = append(list, tenant)
		}
		return list, rows.Err()
	}
}

func seedNotifiableIncident(t *testing.T, ctx context.Context, db *sql.DB, tenant uuid.UUID, clusterUID, canonical string) uuid.UUID {
	t.Helper()
	now := time.Now().UTC()
	findingID := uuid.New()
	incidentID := uuid.New()
	envelope := finding.Envelope{SchemaVersion: "finding-envelope/v2", EventID: findingID.String(), IdempotencyKey: findingID.String(), ResourceCanonicalID: canonical, Namespace: "apps", RuleID: "notify-fixture", RuleFamily: "fixture", NormalizedSymptom: "notify-fixture-symptom", OccurrenceID: findingID.String(), StartsAt: now.Add(-time.Minute), ObservedAt: now, TimeReliable: true, State: "firing", Severity: "warning", Payload: json.RawMessage(`{}`), EvidenceRefs: []string{}}
	if err := envelope.Validate(tenant.String(), sourceIDForTenant(t, db, tenant).String(), clusterUID); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := db.ExecContext(ctx, `INSERT INTO finding.records(tenant_id,finding_id,source_id,cluster_id,schema_version,event_id,payload,observed_at,resource_canonical_id,namespace,cluster_uid,lifecycle_state) VALUES($1,$2,$3,$4,'finding-envelope/v2',$5,$6,$7,$8,'apps',$9,'firing')`, tenant, findingID, sourceIDForTenant(t, db, tenant), clusterIDForTenant(t, db, tenant), findingID.String(), raw, now, canonical, clusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,'apps',$4,$5,'fixture/v1')`, tenant, incidentID, canonical, clusterUID, "sha256:"+strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO incident.finding_links(tenant_id,incident_id,finding_id) VALUES($1,$2,$3)`, tenant, incidentID, findingID); err != nil {
		t.Fatal(err)
	}
	return incidentID
}

type notificationFoundation struct {
	client     mfaClient
	admin      *mfaSession
	operator   mfaSession
	password   string
	secret     string
	ownerID    uuid.UUID
	dispatcher *notification.Service
}

func sourceIDForTenant(t *testing.T, db *sql.DB, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.QueryRow(`SELECT source_id FROM platform.source_registrations WHERE tenant_id=$1 ORDER BY source_id LIMIT 1`, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func clusterIDForTenant(t *testing.T, db *sql.DB, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.QueryRow(`SELECT cluster_id FROM platform.cluster_registrations WHERE tenant_id=$1 ORDER BY cluster_id LIMIT 1`, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func newNotificationFoundation(t *testing.T, ctx context.Context, db *sql.DB, apiPool *pgxpool.Pool, workerPool *pgxpool.Pool, tenant uuid.UUID, clusterUID string, connections ...*source.ConnectionService) notificationFoundation {
	t.Helper()
	sessions, err := identity.NewSessionRepository(apiPool)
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
	authenticator, err := auth.NewNativeAuthenticator(sessions, tenant, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	native, err := httpapi.NewNativeAuthHandlers(sessions, tenant)
	if err != nil {
		t.Fatal(err)
	}
	native.MFA = mfaRepository
	nativeMFA, err := httpapi.NewNativeMFAHandlers(mfaRepository, sessions, tenant, apiPool)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := observability.NewRuntime(ctx, "notification-integration")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	protector := &fixtureModelProtector{}
	allowed := func(host string) bool { return strings.Trim(host, "[]") == "127.0.0.1" }
	deliveryClient := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: receiverRoots(t)}}}
	dispatcher, err := notification.NewService(workerPool, modelconnection.SealerFromProtector(protector), allowed, deliveryClient)
	if err != nil {
		t.Fatal(err)
	}
	apiService, err := notification.NewService(apiPool, modelconnection.SealerFromProtector(protector), allowed, deliveryClient)
	if err != nil {
		t.Fatal(err)
	}
	var sourceConnections *source.ConnectionService
	if len(connections) > 0 {
		sourceConnections = connections[0]
	}
	handler, err := httpapi.NewFoundationHandlerWithNativeMFA(apiPool, authenticator, configregistry.Ed25519TrustStore{}, runtime, &httpapi.SP04Handlers{Pool: apiPool, SigningKey: signingKey, SP05: &httpapi.SP05Handlers{Pool: apiPool, Enabled: true}, Notifications: apiService, SourceConnections: sourceConnections}, native, nativeMFA)
	if err != nil {
		t.Fatal(err)
	}
	client := mfaClient{handler: handler, sessions: sessions}
	const password = "fixture-notification-password"
	newAccount := func(role string, display string, scope string) (mfaSession, uuid.UUID, string) {
		id := uuid.New()
		login := "notify." + id.String()[:12]
		hash, err := identity.HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.accounts(tenant_id,user_id,login_name,display_name,subject,status,password_state,must_change_password,account_revision,credential_version,authorization_version,session_version) VALUES($1,$2,$3,$4,$5,'active','active',false,1,1,1,1)`, tenant, id, login, display, "user:"+id.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.credentials(tenant_id,user_id,credential_version,password_hash,status) VALUES($1,$2,1,$3,'active')`, tenant, id, hash); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,$4,$5::jsonb,1,'active')`, tenant, id, uuid.New(), role, scope); err != nil {
			t.Fatal(err)
		}
		session, _ := mfaLoginWithCookie(t, client, login, password)
		return session, id, login
	}
	admin, _, adminLogin := newAccount("platform_admin", "Notification admin", `{}`)
	ownerScope := `{"clusterUids":["` + clusterUID + `"],"namespaces":["apps"]}`
	operator, ownerID, _ := newAccount("operator", "Notification owner", ownerScope)
	secret, _ := mfaEnrolFactor(t, client, &admin, password)
	_ = adminLogin
	return notificationFoundation{client: client, admin: &admin, operator: operator, password: password, secret: secret, ownerID: ownerID, dispatcher: dispatcher}
}
