package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/configregistry"
	"ops-platform/internal/contract"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/identity"
	"ops-platform/internal/observability"
	"ops-platform/internal/persistence"
)

type businessServiceBeginFence struct {
	pool   *pgxpool.Pool
	mu     sync.Mutex
	before func()
}

func (p *businessServiceBeginFence) Begin(ctx context.Context) (pgx.Tx, error) {
	p.mu.Lock()
	fn := p.before
	p.before = nil
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
	return p.pool.Begin(ctx)
}

func TestBusinessServiceNativeLifecycle(t *testing.T) {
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
	guard := &businessServiceBeginFence{pool: pool}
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
	runtime, err := observability.NewRuntime(ctx, "business-service-native")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(ctx) })
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.NewFoundationHandlerWithNativeAuth(guard, authenticator, configregistry.Ed25519TrustStore{}, runtime, &httpapi.SP04Handlers{Pool: guard, SigningKey: signingKey, SP05: &httpapi.SP05Handlers{Pool: guard, Enabled: true}}, native)
	if err != nil {
		t.Fatal(err)
	}
	client := mfaClient{handler: handler, sessions: sessions}
	const password = "fixture-business-service-password"
	newAccount := func(role string, namespaces []string) (mfaSession, uuid.UUID) {
		id := uuid.New()
		login := "business." + id.String()[:12]
		subject := "user:" + id.String()
		hash, err := identity.HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO identity.accounts(tenant_id,user_id,login_name,display_name,subject,status,password_state,must_change_password,account_revision,credential_version,authorization_version,session_version) VALUES($1,$2,$3,'Service owner',$4,'active','active',false,1,1,1,1)`, bound.TenantID, id, login, subject)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO identity.credentials(tenant_id,user_id,credential_version,password_hash,status) VALUES($1,$2,1,$3,'active')`, bound.TenantID, id, hash)
		if err != nil {
			t.Fatal(err)
		}
		scope, _ := json.Marshal(map[string]any{"clusterUids": []string{bound.ClusterUID}, "namespaces": namespaces})
		_, err = db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,$4,$5,1,'active')`, bound.TenantID, id, uuid.New(), role, scope)
		if err != nil {
			t.Fatal(err)
		}
		session, _ := mfaLoginWithCookie(t, client, login, password)
		return session, id
	}
	operator, _ := newAccount("operator", []string{"apps"})
	owner, ownerID := newAccount("operator", []string{"apps"})
	_, outsideID := newAccount("operator", []string{"private"})
	admin, _ := newAccount("platform_admin", []string{})
	seedResource := func(uid, namespace string) string {
		canonical := "k8s+v1://" + bound.TenantID.String() + "/" + bound.ClusterUID + "/core/Pod/" + uid
		_, err := db.ExecContext(ctx, `INSERT INTO platform.resource_entities(tenant_id,canonical_id,cluster_id,kind,namespace,name,metadata,observed_at) VALUES($1,$2,$3,'Pod',$4,'same-name','{}',clock_timestamp())`, bound.TenantID, canonical, bound.ClusterID, namespace)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO platform.resource_aliases(tenant_id,scope,alias_kind,alias_value,canonical_id,source_id,provenance) VALUES($1,$2,'uid',$3,$4,$5,'{}')`, bound.TenantID, bound.ClusterUID, uid, canonical, bound.SourceID)
		if err != nil {
			t.Fatal(err)
		}
		return canonical
	}
	original := seedResource("uid-original", "apps")
	privateResource := seedResource("uid-private", "private")
	input := func(name string) map[string]any {
		return map[string]any{"clusterUid": bound.ClusterUID, "name": name, "environment": "production", "team": "payments", "resourceCanonicalIds": []string{original}, "responsibleUserIds": []string{ownerID.String()}}
	}
	validate := func(payload map[string]any, fragment string) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		if err := contract.Validate("https://ops.local/schemas/business-service/v1#/$defs/"+fragment, raw); err != nil {
			t.Fatal(err)
		}
	}
	var serviceID string
	var revision float64

	t.Run("member candidates and administrator separation", func(t *testing.T) {
		path := "/api/v1/business-services/member-candidates?clusterUid=" + bound.ClusterUID + "&canonicalIds=" + url.QueryEscape(original)
		status, reply, msg := client.do(t, "GET", path, nil, &operator)
		if status != 200 {
			t.Fatalf("candidates=%d %s", status, msg)
		}
		validate(reply, "memberPage")
		encoded, _ := json.Marshal(reply)
		if !strings.Contains(string(encoded), ownerID.String()) || strings.Contains(string(encoded), outsideID.String()) {
			t.Fatal("candidate scope not respected")
		}
		status, _, msg = client.do(t, "GET", "/api/v1/business-services?clusterUid="+bound.ClusterUID, nil, &admin)
		if status != 403 {
			t.Fatalf("administrator read=%d %s", status, msg)
		}
		status, _, msg = client.do(t, "POST", "/api/v1/business-services", input("admin denied"), &admin)
		if status != 403 {
			t.Fatalf("administrator write=%d %s", status, msg)
		}
	})
	t.Run("create persists real ownership and replay is atomic", func(t *testing.T) {
		key := uuid.NewString()
		body := input("payments")
		status, reply, msg := client.do(t, "POST", "/api/v1/business-services", body, &operator, key)
		if status != 201 {
			t.Fatalf("create=%d %s", status, msg)
		}
		validate(reply, "success")
		view := mfaData(t, reply)
		serviceID = view["serviceId"].(string)
		revision = view["revision"].(float64)
		status, replay, msg := client.do(t, "POST", "/api/v1/business-services", body, &operator, key)
		if status != 201 || mfaData(t, replay)["serviceId"] != serviceID {
			t.Fatalf("replay=%d %s", status, msg)
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.business_service_revisions WHERE tenant_id=$1 AND service_id=$2`, bound.TenantID, serviceID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("immutable revisions=%d %v", n, err)
		}
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND entity_id=$2 AND event_type='business_service.created'`, bound.TenantID, serviceID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("create audit=%d %v", n, err)
		}
		body["team"] = "changed"
		status, _, msg = client.do(t, "POST", "/api/v1/business-services", body, &operator, key)
		if status != 409 {
			t.Fatalf("different body replay=%d %s", status, msg)
		}
	})
	if serviceID == "" {
		t.Fatal("create did not complete")
	}
	if output := os.Getenv("OPS_BUSINESS_BROWSER_OUTPUT"); output != "" {
		incidentIDs := []string{}
		for range 2 {
			id := uuid.NewString()
			incidentIDs = append(incidentIDs, id)
			if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,'apps',$4,$5,'fixture/v1')`, bound.TenantID, id, original, bound.ClusterUID, "sha256:"+strings.Repeat("a", 64)); err != nil {
				t.Fatal(err)
			}
		}
		runBusinessServiceBrowser(t, handler, operator, map[string]any{"clusterUid": bound.ClusterUID, "tenantId": bound.TenantID.String(), "canonicalId": original, "ownerId": ownerID.String(), "incidentIds": incidentIDs}, output)
		var storedRevision, history, created, updated int
		err := db.QueryRowContext(ctx, `SELECT revision,(SELECT count(*) FROM platform.business_service_revisions h WHERE h.tenant_id=s.tenant_id AND h.service_id=s.service_id),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.service_id AND a.event_type='business_service.created'),(SELECT count(*) FROM audit.records a WHERE a.tenant_id=s.tenant_id AND a.entity_id=s.service_id AND a.event_type='business_service.updated') FROM platform.business_services s WHERE tenant_id=$1 AND name='浏览器验收服务'`, bound.TenantID).Scan(&storedRevision, &history, &created, &updated)
		if err != nil || storedRevision != 2 || history != 2 || created != 1 || updated != 1 {
			t.Fatalf("browser persistence revision=%d history=%d audit=%d/%d: %v", storedRevision, history, created, updated, err)
		}
		t.Log("browser persistence: revision=2 immutable_history=2 created_audit=1 updated_audit=1")
		return // Browser mode is separate from the thirteen-group backend regression.
	}
	t.Run("scope and validation cannot persist unauthorized references", func(t *testing.T) {
		body := input("outside")
		body["resourceCanonicalIds"] = []string{privateResource}
		status, _, msg := client.do(t, "POST", "/api/v1/business-services", body, &operator)
		if status != 403 {
			t.Fatalf("outside resource=%d %s", status, msg)
		}
		body = input("invalid member")
		body["responsibleUserIds"] = []string{outsideID.String()}
		status, _, msg = client.do(t, "POST", "/api/v1/business-services", body, &operator)
		if status != 400 {
			t.Fatalf("outside member=%d %s", status, msg)
		}
		body = input("unknown field")
		body["namespace"] = "apps"
		status, _, msg = client.do(t, "POST", "/api/v1/business-services", body, &operator)
		if status != 400 {
			t.Fatalf("extra field=%d %s", status, msg)
		}
		noCSRF := operator
		noCSRF.csrf = ""
		status, _, msg = client.do(t, "POST", "/api/v1/business-services", input("no CSRF"), &noCSRF)
		if status != 403 {
			t.Fatalf("missing CSRF=%d %s", status, msg)
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.business_services`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("failed writes persisted=%d %v", n, err)
		}
	})
	t.Run("edit, optimistic revision and append-only history", func(t *testing.T) {
		body := input("payments")
		body["expectedRevision"] = revision
		body["team"] = "platform"
		status, reply, msg := client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
		if status != 200 {
			t.Fatalf("edit=%d %s", status, msg)
		}
		validate(reply, "success")
		revision = mfaData(t, reply)["revision"].(float64)
		status, _, msg = client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
		if status != 409 {
			t.Fatalf("stale edit=%d %s", status, msg)
		}
		if _, err := db.ExecContext(ctx, `UPDATE platform.business_service_revisions SET recorded_by='rewritten' WHERE tenant_id=$1 AND service_id=$2`, bound.TenantID, serviceID); err == nil {
			t.Fatal("immutable revision was rewritten")
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.business_service_revisions WHERE tenant_id=$1 AND service_id=$2`, bound.TenantID, serviceID).Scan(&n); err != nil || n != 2 {
			t.Fatalf("revision history=%d %v", n, err)
		}
	})
	t.Run("concurrent edits serialize to one revision conflict", func(t *testing.T) {
		body := input("payments")
		body["expectedRevision"] = revision
		type result struct {
			status   int
			revision float64
		}
		results := make(chan result, 2)
		var group sync.WaitGroup
		for range 2 {
			group.Add(1)
			go func() {
				defer group.Done()
				status, reply, _ := client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
				v := float64(0)
				if status == 200 {
					v = mfaData(t, reply)["revision"].(float64)
				}
				results <- result{status, v}
			}()
		}
		group.Wait()
		close(results)
		counts := map[int]int{}
		for r := range results {
			counts[r.status]++
			if r.status == 200 {
				revision = r.revision
			}
		}
		if counts[200] != 1 || counts[409] != 1 {
			t.Fatalf("concurrent statuses=%v", counts)
		}
	})
	t.Run("partially visible services are hidden as a whole", func(t *testing.T) {
		hidden := uuid.New()
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,ARRAY['apps','private'],'hidden business','production','private','fixture','fixture')`, bound.TenantID, hidden, bound.ClusterUID); err != nil {
			t.Fatal(err)
		}
		for _, canonical := range []string{original, privateResource} {
			if _, err := db.ExecContext(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) SELECT tenant_id,$2,canonical_id,namespace,name,kind FROM platform.resource_entities WHERE tenant_id=$1 AND canonical_id=$3`, bound.TenantID, hidden, canonical); err != nil {
				t.Fatal(err)
			}
		}
		status, reply, msg := client.do(t, "GET", "/api/v1/business-services?clusterUid="+bound.ClusterUID, nil, &operator)
		if status != 200 || len(reply["data"].([]any)) != 1 || strings.Contains(msg, hidden.String()) || strings.Contains(msg, "hidden business") {
			t.Fatalf("partial service leaked=%d %s", status, msg)
		}
		status, _, msg = client.do(t, "GET", "/api/v1/business-services/"+hidden.String(), nil, &operator)
		if status != 404 {
			t.Fatalf("partial service detail=%d %s", status, msg)
		}
		status, _, msg = client.do(t, "GET", "/api/v1/incidents?clusterUid="+bound.ClusterUID+"&businessServiceId="+hidden.String(), nil, &operator)
		if status != 404 {
			t.Fatalf("partial service incident filter=%d %s", status, msg)
		}
		status, _, _ = client.do(t, "GET", "/api/v1/business-services/"+uuid.NewString(), nil, &operator)
		if status != 404 {
			t.Fatalf("missing detail distinguishable=%d", status)
		}
	})
	t.Run("tenant RLS and empty member selectors fail closed", func(t *testing.T) {
		foreign := uuid.New()
		if err := persistence.WithTenantTx(ctx, pool, foreign, func(tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM platform.business_services`).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				t.Fatal("foreign tenant read services")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := persistence.WithTenantTx(ctx, pool, bound.TenantID, func(tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM identity.business_service_members($1,$2,NULL,NULL,NULL,100)`, bound.TenantID, bound.ClusterUID).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				t.Fatal("NULL namespace selector enumerated members")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("related incidents use exact service resources and revision-bound cursors", func(t *testing.T) {
		wanted := map[string]bool{}
		for range 2 {
			id := uuid.NewString()
			wanted[id] = true
			if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,'apps',$4,$5,'fixture/v1')`, bound.TenantID, id, original, bound.ClusterUID, "sha256:"+strings.Repeat("a", 64)); err != nil {
				t.Fatal(err)
			}
		}
		unrelated := seedResource("uid-unrelated", "apps")
		if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,'apps',$4,$5,'fixture/v1')`, bound.TenantID, uuid.New(), unrelated, bound.ClusterUID, "sha256:"+strings.Repeat("b", 64)); err != nil {
			t.Fatal(err)
		}
		path := "/api/v1/incidents?clusterUid=" + bound.ClusterUID + "&businessServiceId=" + serviceID + "&limit=1"
		status, reply, msg := client.do(t, "GET", path, nil, &operator)
		if status != 200 {
			t.Fatalf("related page=%d %s", status, msg)
		}
		items := reply["data"].([]any)
		if len(items) != 1 || !wanted[items[0].(map[string]any)["incidentId"].(string)] {
			t.Fatalf("wrong related root=%s", msg)
		}
		cursor := reply["meta"].(map[string]any)["nextCursor"].(string)
		next := path + "&cursor=" + url.QueryEscape(cursor)
		status, reply, msg = client.do(t, "GET", next, nil, &operator)
		if status != 200 || len(reply["data"].([]any)) != 1 {
			t.Fatalf("second related page=%d %s", status, msg)
		}
		status, _, msg = client.do(t, "GET", next, nil, &owner)
		if status != 409 {
			t.Fatalf("cross-user cursor=%d %s", status, msg)
		}
		body := input("payments")
		body["expectedRevision"] = revision
		body["team"] = "new responsibility"
		status, reply, msg = client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
		if status != 200 {
			t.Fatalf("revision update=%d %s", status, msg)
		}
		revision = mfaData(t, reply)["revision"].(float64)
		status, _, msg = client.do(t, "GET", next, nil, &operator)
		if status != 409 {
			t.Fatalf("stale ownership cursor=%d %s", status, msg)
		}
		status, _, msg = client.do(t, "GET", path+"&businessServiceId="+uuid.NewString(), nil, &operator)
		if status != 400 {
			t.Fatalf("duplicate service selector=%d %s", status, msg)
		}
	})
	t.Run("same-name replacement never inherits ownership", func(t *testing.T) {
		if _, err := db.ExecContext(ctx, `UPDATE platform.resource_entities SET deleted_at=clock_timestamp() WHERE tenant_id=$1 AND canonical_id=$2`, bound.TenantID, original); err != nil {
			t.Fatal(err)
		}
		replacement := seedResource("uid-replacement", "apps")
		status, reply, msg := client.do(t, "GET", "/api/v1/business-services/"+serviceID, nil, &operator)
		if status != 200 {
			t.Fatalf("historical ownership=%d %s", status, msg)
		}
		validate(reply, "success")
		refs := mfaData(t, reply)["resources"].([]any)
		ref := refs[0].(map[string]any)
		if ref["canonicalId"] != original || ref["state"] != "retired" {
			t.Fatal("old UID rebound or retirement hidden")
		}
		status, reply, msg = client.do(t, "GET", "/api/v1/business-services?clusterUid="+bound.ClusterUID+"&canonicalId="+url.QueryEscape(replacement), nil, &operator)
		if status != 200 || len(reply["data"].([]any)) != 0 {
			t.Fatalf("replacement inherited ownership=%d %s", status, msg)
		}
		// An explicit, versioned resource replacement is allowed.
		body := input("payments")
		body["resourceCanonicalIds"] = []string{replacement}
		body["expectedRevision"] = revision
		status, reply, msg = client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
		if status != 200 {
			t.Fatalf("explicit replacement=%d %s", status, msg)
		}
		revision = mfaData(t, reply)["revision"].(float64)
	})
	t.Run("withdrawn responsible member remains unavailable without identity substitution", func(t *testing.T) {
		if _, err := db.ExecContext(ctx, `UPDATE identity.accounts SET status='disabled',authorization_version=authorization_version+1 WHERE tenant_id=$1 AND user_id=$2`, bound.TenantID, ownerID); err != nil {
			t.Fatal(err)
		}
		status, reply, msg := client.do(t, "GET", "/api/v1/business-services/"+serviceID, nil, &operator)
		if status != 200 {
			t.Fatalf("disabled owner=%d %s", status, msg)
		}
		validate(reply, "success")
		members := mfaData(t, reply)["responsibleMembers"].([]any)
		m := members[0].(map[string]any)
		if m["userId"] != ownerID.String() || m["state"] != "unavailable" {
			t.Fatal("disabled owner substituted or treated as eligible")
		}
		status, _, _ = client.do(t, "GET", "/api/v1/business-services/"+serviceID, nil, &owner)
		if status != 401 {
			t.Fatalf("disabled owner session=%d", status)
		}
	})
	t.Run("disabled or narrowed source is unavailable without losing stable ownership", func(t *testing.T) {
		if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET data_scope_mapping=jsonb_set(data_scope_mapping,'{scopes,namespace}','["private"]') WHERE tenant_id=$1 AND source_id=$2`, bound.TenantID, bound.SourceID); err != nil {
			t.Fatal(err)
		}
		status, reply, msg := client.do(t, "GET", "/api/v1/business-services/"+serviceID, nil, &operator)
		if status != 200 {
			t.Fatalf("narrowed source ownership=%d %s", status, msg)
		}
		refs := mfaData(t, reply)["resources"].([]any)
		if refs[0].(map[string]any)["state"] != "unavailable" {
			t.Fatal("narrowed source presented as observed")
		}
		if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, bound.TenantID, bound.SourceID); err != nil {
			t.Fatal(err)
		}
		status, reply, msg = client.do(t, "GET", "/api/v1/business-services/"+serviceID, nil, &operator)
		if status != 200 {
			t.Fatalf("disabled source ownership=%d %s", status, msg)
		}
		refs = mfaData(t, reply)["resources"].([]any)
		if refs[0].(map[string]any)["state"] != "unavailable" {
			t.Fatal("disabled source presented as observed")
		}
	})
	t.Run("unlink last resource retains the original service permission boundary", func(t *testing.T) {
		body := input("payments")
		body["resourceCanonicalIds"] = []string{}
		body["responsibleUserIds"] = []string{operator.userID.String()}
		body["expectedRevision"] = revision
		status, reply, msg := client.do(t, "PATCH", "/api/v1/business-services/"+serviceID, body, &operator)
		if status != 200 {
			t.Fatalf("unlink last resource=%d %s", status, msg)
		}
		validate(reply, "success")
		view := mfaData(t, reply)
		if len(view["resources"].([]any)) != 0 || len(view["namespaceScope"].([]any)) != 1 || view["namespaceScope"].([]any)[0] != "apps" {
			t.Fatal("empty service lost its namespace boundary")
		}
		status, reply, msg = client.do(t, "GET", "/api/v1/business-services?clusterUid="+bound.ClusterUID, nil, &operator)
		if status != 200 || len(reply["data"].([]any)) != 1 {
			t.Fatalf("empty service listing=%d %s", status, msg)
		}
		status, reply, msg = client.do(t, "GET", "/api/v1/business-services/member-candidates?clusterUid="+bound.ClusterUID+"&serviceId="+serviceID, nil, &operator)
		if status != 200 {
			t.Fatalf("empty service candidates=%d %s", status, msg)
		}
		encoded, _ := json.Marshal(reply)
		if strings.Contains(string(encoded), outsideID.String()) {
			t.Fatal("empty service member list widened to private namespace")
		}
		status, reply, msg = client.do(t, "GET", "/api/v1/incidents?clusterUid="+bound.ClusterUID+"&businessServiceId="+serviceID, nil, &operator)
		if status != 200 || len(reply["data"].([]any)) != 0 {
			t.Fatalf("empty service must not expose all incidents=%d %s", status, msg)
		}
	})
	t.Run("revocation between authentication and write transaction prevents commit", func(t *testing.T) {
		guard.mu.Lock()
		guard.before = func() {
			if _, err := db.ExecContext(ctx, `UPDATE identity.accounts SET authorization_version=authorization_version+1 WHERE tenant_id=$1 AND user_id=$2`, bound.TenantID, operator.userID); err != nil {
				t.Fatal(err)
			}
		}
		guard.mu.Unlock()
		body := input("late write")
		status, _, msg := client.do(t, "POST", "/api/v1/business-services", body, &operator)
		if status != 403 {
			t.Fatalf("late revocation=%d %s", status, msg)
		}
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.business_services WHERE name='late write'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("late write persisted=%d %v", n, err)
		}
	})
}
