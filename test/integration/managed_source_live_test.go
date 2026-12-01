package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"github.com/jackc/pgx/v5"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"ops-platform/internal/auth"
	"ops-platform/internal/persistence"
	"ops-platform/internal/source"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/app"
	platformarchive "ops-platform/internal/archive"
	"ops-platform/internal/bundle"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/evidence"
	"ops-platform/internal/identity"
	"ops-platform/internal/integrations/openbao"
	"ops-platform/internal/integrations/s3"
	"ops-platform/internal/observability"
	"ops-platform/internal/resource"
)

func sourceWriteProof(t *testing.T, f notificationFoundation, method, path string, body map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := bundle.CanonicalizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if method == "POST" && strings.HasSuffix(path, "/connection") {
		mac := hmac.New(sha256.New, []byte(f.admin.csrf))
		mac.Write(canonical)
		canonical = []byte("hmac-sha256:" + hex.EncodeToString(mac.Sum(nil)))
	}
	target := map[string]any{"kind": "administrative_write", "write": map[string]any{"method": method, "path": path, "bodyDigest": "sha256:" + identity.DigestHex(identity.DigestSHA256(canonical))}}
	code, challenge, message := f.client.do(t, "POST", "/api/v1/auth/step-up-challenges", map[string]any{"operation": "source_administration", "target": target, "expectedSessionVersion": f.admin.sessionVersion}, f.admin)
	if code != 201 {
		t.Fatalf("source challenge=%d %s", code, message)
	}
	id := mfaData(t, challenge)["challengeId"].(string)
	boundary := (identity.TOTPStep(time.Now().UTC()) + 1) * identity.TOTPPeriodSeconds
	if wait := time.Until(time.Unix(boundary, 0).Add(300 * time.Millisecond)); wait > 0 {
		time.Sleep(wait)
	}
	for index, method := range []string{"password", "totp"} {
		credential := f.password
		if method == "totp" {
			credential = mfaCurrentCode(t, f.secret)
		}
		code, payload, message := f.client.do(t, "POST", "/api/v1/auth/step-up-challenges/"+id+":verify", map[string]any{"method": method, "credential": credential, "expectedChallengeRevision": index + 1}, f.admin)
		if code != 200 || method == "totp" && mfaData(t, payload)["verified"] != true {
			t.Fatalf("source proof %s=%d %s", method, code, message)
		}
	}
	f.admin.stepUpChallenge = id
}

// Actual local Kubernetes + actual TLS OpenBao/TokenReview + native Foundation
// + restricted SQL roles. No model or external hardware backend is implied.
func TestManagedSourceNativeRuntimeLive(t *testing.T) {
	if os.Getenv("OPS_MANAGED_SOURCE_LIVE") != "1" {
		t.Skip("owned managed-source live harness required")
	}
	tenant, originalSource := uuid.New(), uuid.New()
	collector, namespace := sp04OwnedKubernetes(t, context.Background(), tenant.String(), originalSource.String())
	ctx, db, worker, b := sp05DatabaseTimed(t, 8*time.Minute, sp05Seed{Tenant: tenant, Source: originalSource, ClusterUID: collector.ClusterUID, Namespace: namespace, Backend: collector.BackendLogicalID})
	if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, tenant, originalSource); err != nil {
		t.Fatal(err)
	}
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
	endpoint, err := url.Parse(collector.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP(endpoint.Hostname())
	if ip == nil {
		t.Fatal("owned live gate requires literal endpoint")
	}
	prefix := "/32"
	if ip.To4() == nil {
		prefix = "/128"
	}
	// Explicit negative protocol fixture: reachable identity endpoint but no
	// core read authority. It is not a second actual Kubernetes cluster.
	deniedBackend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/namespaces/kube-system" {
			w.Write([]byte(`{"metadata":{"uid":"fixture-denied-cluster"}}`))
			return
		}
		if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			w.Write([]byte(`{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":false}}`))
			return
		}
		w.WriteHeader(403)
	}))
	t.Cleanup(deniedBackend.Close)
	deniedURL, _ := url.Parse(deniedBackend.URL)
	t.Setenv("SOURCE_ALLOWED_CIDRS", ip.String()+prefix+",127.0.0.1/32")
	port := endpoint.Port()
	if port == "" {
		port = "443"
	}
	t.Setenv("SOURCE_ALLOWED_PORTS", port+","+deniedURL.Port())
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_API_TOKEN_FILE"))
	connections, err := app.NewSourceConnectionService(api, "ops-api")
	if err != nil {
		t.Fatal(err)
	}
	foundation := newNotificationFoundation(t, ctx, db, api, worker, b.TenantID, b.ClusterUID, connections)
	// Only this test's owned object is created/recreated; no main resources mutate.
	canary := func() string {
		sp04Kubectl(t, ctx, []byte(`{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"managed-source-canary","namespace":"`+namespace+`"},"data":{"scope":"owned-test"}}`), "create", "-f", "-")
		return strings.TrimSpace(string(sp04Kubectl(t, ctx, nil, "get", "configmap", "managed-source-canary", "-n", namespace, "-o", "jsonpath={.metadata.uid}")))
	}
	firstUID := canary()
	registration := map[string]any{"sourceType": "kubernetes", "instanceKey": "native-managed-k8s", "clusterId": b.ClusterID.String(), "authRef": "openbao://sources/native-managed-k8s", "allowedSchemas": []string{"finding-envelope/v2"}, "backendLogicalId": "native-managed-k8s", "dataScopeMapping": map[string]any{"scopes": map[string][]string{"cluster": {b.ClusterUID}, "namespace": {namespace}}}}
	sourceWriteProof(t, foundation, "POST", "/api/v1/admin/source-registrations", registration)
	status, created, message := foundation.client.do(t, "POST", "/api/v1/admin/source-registrations", registration, foundation.admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("source create=%d %s", status, message)
	}
	id := mfaData(t, created)["sourceId"].(string)
	path := "/api/v1/admin/source-registrations/" + id
	config, _ := sp04RuntimeTLS(t, namespace)
	config.Clusters = nil
	config.Sources = nil
	file := sp04ConfigFile(t, config)
	t.Setenv("SP04_RUNTIME_FILE", file)
	materialRoot := t.TempDir()
	t.Setenv("SOURCE_MATERIAL_DIRECTORY", materialRoot)
	t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_WORKER_TOKEN_FILE"))
	runtime, err := observability.NewRuntime(ctx, "managed-source-live")
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close(context.Background())
	baoCA, err := os.ReadFile(os.Getenv("OPENBAO_CA_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	baoRoot, err := os.ReadFile(os.Getenv("OPS_SOURCE_BAO_ROOT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	archiveBao, err := openbao.NewClient(openbao.ClientConfig{Address: os.Getenv("OPENBAO_ADDR"), ServerName: "localhost", CACertBundle: baoCA, Token: string(baoRoot), ServiceDomain: os.Getenv("OPENBAO_SERVICE_DOMAIN")})
	if err != nil {
		t.Fatal(err)
	}
	archiveProtector, err := platformcrypto.NewTransitProtector(archiveBao, "evidence-archive")
	if err != nil {
		t.Fatal(err)
	}
	bucket := "managed-source-" + uuid.NewString()[:8]
	objectFixture := newRoleTenantS3Fixture(t, []uuid.UUID{tenant}, bucket)
	credentials, err := os.ReadFile(objectFixture.CredentialFile)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := s3.NewTenantClient(s3.Config{Endpoint: objectFixture.Endpoint, CACertBundle: objectFixture.CA, Bucket: bucket}, credentials)
	if err != nil {
		t.Fatal(err)
	}
	store, err := platformarchive.NewStore(backend, 256<<10)
	if err != nil {
		t.Fatal(err)
	}
	archive := &evidence.ArchiveService{Pool: worker, Store: store, Protector: archiveProtector, BackendLogicalID: config.ArchiveBackendLogicalID}
	stop, err := app.StartSP04Worker(ctx, worker, archive, runtime)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			stop()
		}
	}()
	token, err := os.ReadFile(collector.TokenFile)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(collector.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	connection := map[string]any{"expectedRevision": 1, "endpoint": collector.Endpoint, "caPem": string(ca), "mode": "bearer", "username": "", "password": "", "token": strings.TrimSpace(string(token)), "leaseNamespace": namespace, "leaseName": collector.LeaseName, "controllerEndpoint": "", "domainId": ""}
	// Operator-only identities cannot upload credentials, even on this known path.
	if status, _, _ := foundation.client.do(t, "POST", path+"/connection", connection, &foundation.operator); status != 403 {
		t.Fatalf("operator uploaded source material: %d", status)
	}
	sourceWriteProof(t, foundation, "POST", path+"/connection", connection)
	key := uuid.NewString()
	status, saved, first := foundation.client.do(t, "POST", path+"/connection", connection, foundation.admin, key)
	if status != 200 {
		t.Fatalf("connection save=%d %s", status, first)
	}
	status, _, again := foundation.client.do(t, "POST", path+"/connection", connection, foundation.admin, key)
	if status != 200 || first != again {
		t.Fatal("material replay changed response or saved twice")
	}
	if strings.Contains(first, string(token)) || strings.Contains(first, connection["token"].(string)) {
		t.Fatal("source token leaked in response")
	}
	_ = saved
	wait := func(label string, predicate func() bool) {
		t.Helper()
		deadline := time.Now().Add(65 * time.Second)
		for time.Now().Before(deadline) {
			if predicate() {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(300 * time.Millisecond):
			}
		}
		t.Fatal("managed source timeout: " + label)
	}
	observed := func(revision int64, uid string) bool {
		var kinds, objects int
		err := db.QueryRowContext(ctx, `SELECT count(DISTINCT gvr) FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND source_revision=$3 AND watch_connected AND watch_continuous AND NOT has_error AND observed_at>clock_timestamp()-interval '30 seconds'`, tenant, id, revision).Scan(&kinds)
		canonical := (resource.CanonicalID{Domain: "k8s", Tenant: tenant.String(), Scope: b.ClusterUID, APIGroup: "core", Kind: "ConfigMap", StableID: uid}).String()
		err2 := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.resource_entities WHERE tenant_id=$1 AND canonical_id=$2 AND deleted_at IS NULL`, tenant, canonical).Scan(&objects)
		return err == nil && err2 == nil && kinds >= 17 && objects == 1
	}
	wait("initial real collection", func() bool { return observed(2, firstUID) })
	var beforeCollector string
	if err := db.QueryRowContext(ctx, `SELECT collector_id::text FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND gvr='/v1/configmaps' AND source_revision=2 AND watch_connected ORDER BY observed_at DESC LIMIT 1`, tenant, id).Scan(&beforeCollector); err != nil {
		t.Fatal(err)
	}
	badTenant, badCluster := uuid.New(), uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.tenants(tenant_id,slug,display_name) VALUES($1,$2,'Negative protocol fixture')`, badTenant, "bad-"+badTenant.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.cluster_registrations(tenant_id,cluster_id,cluster_uid,display_name) VALUES($1,$2,'fixture-denied-cluster','Negative protocol fixture')`, badTenant, badCluster); err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: badTenant, Subject: "fixture-negative-admin", Roles: []auth.Role{auth.PlatformAdmin}}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,$3,'platform_admin')`, badTenant, uuid.New(), actor.Subject); err != nil {
		t.Fatal(err)
	}
	registrationService, _ := source.NewService(api, nil)
	badSource, err := registerSourceInTenant(ctx, api, registrationService, actor, source.RegisterCommand{SourceType: "kubernetes", InstanceKey: "negative-protocol-source", ClusterID: &badCluster, AuthRef: "openbao://negative/source", AllowedSchemas: []string{"finding-envelope/v2"}, BackendLogicalID: "negative-protocol", DataScopeMapping: source.DataScopeMapping{Scopes: map[string][]string{"cluster": {"fixture-denied-cluster"}, "namespace": {namespace}}}})
	if err != nil {
		t.Fatal(err)
	}
	badInput := source.ConnectionInput{ExpectedRevision: 1, Endpoint: deniedBackend.URL, Mode: "bearer", Token: strings.TrimSpace(string(token)), CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: deniedBackend.Certificate().Raw})), LeaseNamespace: namespace, LeaseName: collector.LeaseName}
	if err := persistence.WithTenantTx(ctx, api, badTenant, func(tx pgx.Tx) error {
		_, err := connections.Save(ctx, tx, actor, badSource.SourceID, badInput)
		return err
	}); err != nil {
		t.Fatal("negative fixture connection save", err)
	}
	wait("denied source isolated before replacement", func() bool {
		var denied int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.source_permission_checks WHERE tenant_id=$1 AND source_id=$2 AND state IN('failed','unknown')`, badTenant, badSource.SourceID).Scan(&denied)
		return err == nil && denied > 0
	})
	var afterCollector string
	if err := db.QueryRowContext(ctx, `SELECT collector_id::text FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND gvr='/v1/configmaps' AND source_revision=2 AND watch_connected ORDER BY observed_at DESC LIMIT 1`, tenant, id).Scan(&afterCollector); err != nil || beforeCollector != afterCollector || !observed(2, firstUID) {
		t.Fatal("bad new source replaced healthy collector", err)
	}
	// Reference-only rotation intentionally has no matching sealed generation.
	if err := persistence.WithTenantTx(ctx, api, badTenant, func(tx pgx.Tx) error {
		_, err := registrationService.RotateCredential(ctx, tx, actor, badSource.SourceID, source.CredentialRotationCommand{ExpectedRevision: 2, AuthRef: "openbao://negative/missing"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wait("missing managed material negative SQL receipt", func() bool {
		var count int
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.source_credential_observations WHERE tenant_id=$1 AND source_id=$2 AND state='unavailable' AND reason='managed_material_unavailable'`, badTenant, badSource.SourceID).Scan(&count)
		return err == nil && count > 0 && observed(2, firstUID)
	})
	t.Log("negative TLS protocol fixture: readable identity but denied core admission and missing current material cannot replace another tenant's healthy collector; negative receipts persist under actual schema/roles")
	t.Log("native API registration/material save and replay -> real Worker 17 core list/watch proofs and exact ConfigMap UID")
	change := func(revision int64, state string) {
		body := map[string]any{"expectedRevision": revision, "status": state}
		sourceWriteProof(t, foundation, "PATCH", path, body)
		code, _, message := foundation.client.do(t, "PATCH", path, body, foundation.admin, uuid.NewString())
		if code != 200 {
			t.Fatalf("source state=%d %s", code, message)
		}
	}
	change(2, "disabled")
	wait("old watches joined", func() bool {
		var kinds int
		err := db.QueryRowContext(ctx, `SELECT count(DISTINCT gvr) FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND source_revision=2 AND checkpoint_kind='stop'`, tenant, id).Scan(&kinds)
		return err == nil && kinds >= 17
	})
	sp04Kubectl(t, ctx, nil, "delete", "configmap", "managed-source-canary", "-n", namespace)
	secondUID := canary()
	if secondUID == firstUID {
		t.Fatal("real replacement reused UID")
	}
	change(3, "active")
	wait("automatic resume exact replacement UID", func() bool { return observed(4, secondUID) })
	t.Log("native disable stops and joins old watches; native reenable resamples same-name/new-UID object without changing deployment files")
	replacement := strings.TrimSpace(string(sp04Kubectl(t, ctx, nil, "create", "token", "collector", "-n", namespace, "--duration=30m")))
	if replacement == connection["token"] {
		t.Fatal("test issuer returned same JWT")
	}
	connection["expectedRevision"] = 4
	connection["token"] = replacement
	sourceWriteProof(t, foundation, "POST", path+"/connection", connection)
	status, _, message = foundation.client.do(t, "POST", path+"/connection", connection, foundation.admin, uuid.NewString())
	if status != 200 {
		t.Fatalf("source rotation=%d %s", status, message)
	}
	wait("automatic rotated material", func() bool { return observed(5, secondUID) })
	// All prior plaintext temporary revisions disappear after old workers join.
	dirs, err := os.ReadDir(materialRoot)
	if err != nil || len(dirs) != 1 {
		t.Fatal("worker material owner directory missing", err)
	}
	revisions, err := os.ReadDir(materialRoot + string(os.PathSeparator) + dirs[0].Name())
	if err != nil || len(revisions) != 1 {
		t.Fatal("old decrypted source materials retained", err)
	}
	stop()
	stopped = true
	dirs, err = os.ReadDir(materialRoot)
	if err != nil || len(dirs) != 0 {
		t.Fatal("worker shutdown retained plaintext material", err)
	}
	restartedAt := time.Now().UTC()
	stop, err = app.StartSP04Worker(ctx, worker, archive, runtime)
	if err != nil {
		t.Fatal(err)
	}
	stopped = false
	wait("restart decrypt and collect", func() bool {
		var kinds int
		err := db.QueryRowContext(ctx, `SELECT count(DISTINCT gvr) FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND source_revision=5 AND watch_connected AND watch_continuous AND NOT has_error AND observed_at>$3`, tenant, id, restartedAt).Scan(&kinds)
		return err == nil && kinds >= 17 && observed(5, secondUID)
	})
	var count int
	var cipher, auditPayload string
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM platform.source_connection_materials WHERE tenant_id=$1 AND source_id=$2`, tenant, id).Scan(&count); err != nil || count != 2 {
		t.Fatal("material replay/rotation version count", count, err)
	}
	if err = db.QueryRowContext(ctx, `SELECT envelope->>'ciphertext' FROM platform.source_connection_materials WHERE tenant_id=$1 AND source_id=$2 AND credential_revision=3`, tenant, id).Scan(&cipher); err != nil || !strings.HasPrefix(cipher, "vault:v") {
		t.Fatal("real Transit envelope missing", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT coalesce(jsonb_agg(record)::text,'[]') FROM audit.records WHERE tenant_id=$1`, tenant).Scan(&auditPayload); err != nil || strings.Contains(auditPayload, replacement) {
		t.Fatal("credential appeared in audit", err)
	}
	t.Log("actual source credential rotation and Worker restart recover from sealed SQL material; no runtime-file rewrite or manual unseal; old plaintext files removed")
	// A cached success cannot be replayed after the administrator loses authority.
	if _, err = db.ExecContext(ctx, `UPDATE identity.role_grants SET status='revoked',revoked_at=clock_timestamp(),revoked_reason='managed-source replay regression' WHERE tenant_id=$1 AND user_id=$2`, tenant, foundation.admin.userID); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := foundation.client.do(t, "POST", path+"/connection", connection, foundation.admin, key); status != 403 && status != 401 {
		t.Fatal("revoked administrator replayed a material write", status)
	}
}
