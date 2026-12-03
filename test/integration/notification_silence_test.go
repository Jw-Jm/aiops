package integration

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"crypto/tls"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/bundle"
	"ops-platform/internal/finding"
	"ops-platform/internal/identity"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/notification"
	"ops-platform/internal/resource"
)

// Real SQL, real native step-up chain and the real dispatcher pass cover the
// silence and rule-link closure: matching, boundaries, expiry, scope
// admission, concurrent revision, duplicate submission, retry denial and the
// existing delivery chain regression. The receiver is an isolated TLS
// endpoint; nothing here is a real-notification acceptance claim.
func TestNotificationSilencesRuleLinksAndTraceability(t *testing.T) {
	ctx, db, workerPool, bound := sp05DatabaseTimed(t, 20*time.Minute)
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

	ok := isolatedReceiver(t, &sync.Map{}, func(w http.ResponseWriter) { w.WriteHeader(200) })

	foundation := newNotificationFoundation(t, ctx, db, apiPool, workerPool, bound.TenantID, bound.ClusterUID)
	client := foundation.client
	admin := foundation.admin
	prove := func(method, path string, body map[string]any) {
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
			t.Fatalf("silence challenge=%d %s", status, message)
		}
		id := mfaData(t, challenge)["challengeId"].(string)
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
				t.Fatalf("silence proof %s=%d %s", method2, status, message)
			}
		}
		admin.stepUpChallenge = id
	}

	canonicalFor := func(stable string) string {
		return resource.CanonicalID{Domain: "k8s", Tenant: bound.TenantID.String(), Scope: bound.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: stable}.String()
	}
	foreignCanonical := resource.CanonicalID{Domain: "k8s", Tenant: uuid.Must(uuid.NewV7()).String(), Scope: bound.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: "uid-foreign"}.String()
	seedIncident := func(stable, namespace, ruleID, ruleFamily string) uuid.UUID {
		t.Helper()
		now := time.Now().UTC()
		findingID := uuid.New()
		incidentID := uuid.New()
		envelope := finding.Envelope{SchemaVersion: "finding-envelope/v2", EventID: findingID.String(), IdempotencyKey: findingID.String(), ResourceCanonicalID: canonicalFor(stable), Namespace: namespace, RuleID: ruleID, RuleFamily: ruleFamily, NormalizedSymptom: "silence-fixture-" + stable, OccurrenceID: findingID.String(), StartsAt: now.Add(-time.Minute), ObservedAt: now, TimeReliable: true, State: "firing", Severity: "warning", Payload: json.RawMessage(`{}`), EvidenceRefs: []string{}}
		if err := envelope.Validate(bound.TenantID.String(), sourceIDForTenant(t, db, bound.TenantID).String(), bound.ClusterUID); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(envelope)
		fingerprint := "sha256:" + strings.Repeat(strings.ReplaceAll(stable, "-", ""), 8)[:64]
		if _, err := db.ExecContext(ctx, `INSERT INTO finding.records(tenant_id,finding_id,source_id,cluster_id,schema_version,event_id,payload,observed_at,resource_canonical_id,namespace,cluster_uid,lifecycle_state) VALUES($1,$2,$3,$4,'finding-envelope/v2',$5,$6,$7,$8,$9,$10,'firing')`, bound.TenantID, findingID, sourceIDForTenant(t, db, bound.TenantID), clusterIDForTenant(t, db, bound.TenantID), findingID.String(), raw, now, canonicalFor(stable), namespace, bound.ClusterUID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,$4,$5,$6,'fixture/v1')`, bound.TenantID, incidentID, canonicalFor(stable), namespace, bound.ClusterUID, fingerprint); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO incident.finding_links(tenant_id,incident_id,finding_id) VALUES($1,$2,$3)`, bound.TenantID, incidentID, findingID); err != nil {
			t.Fatal(err)
		}
		return incidentID
	}
	runPass := func() {
		t.Helper()
		if err := foundation.dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
			t.Fatal(err)
		}
	}
	receipts := func(incident uuid.UUID) int {
		t.Helper()
		var count int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2 AND kind='incident_open'`, bound.TenantID, incident).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	suppressionRows := func(where string, args ...any) int {
		t.Helper()
		var count int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_suppressions WHERE tenant_id=$1 AND `+where, append([]any{bound.TenantID}, args...)...).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	seedSilenceBody := func(name, namespace, canonical string, startOffset, endOffset time.Duration) map[string]any {
		body := map[string]any{"name": name, "clusterUid": bound.ClusterUID, "startsAt": time.Now().UTC().Add(startOffset).Format(time.RFC3339Nano), "endsAt": time.Now().UTC().Add(endOffset).Format(time.RFC3339Nano), "reason": "验收" + name}
		if namespace != "" {
			body["namespace"] = namespace
		}
		if canonical != "" {
			body["resourceCanonicalId"] = canonical
		}
		return body
	}
	createSilence := func(name, namespace, canonical string, startOffset, endOffset time.Duration) (string, int64) {
		t.Helper()
		path := "/api/v1/admin/silences"
		body := seedSilenceBody(name, namespace, canonical, startOffset, endOffset)
		prove(http.MethodPost, path, body)
		status, reply, message := client.do(t, http.MethodPost, path, body, admin)
		if status != 201 {
			t.Fatalf("silence %s create=%d %s", name, status, message)
		}
		return mfaData(t, reply)["silenceId"].(string), int64(mfaData(t, reply)["revision"].(float64))
	}

	// Reads work without step-up; the write path refuses unverified requests.
	status, _, message := client.do(t, http.MethodGet, "/api/v1/admin/silences", nil, admin)
	if status != 200 {
		t.Fatalf("silence list=%d %s", status, message)
	}
	admin.stepUpChallenge = ""
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/silences", seedSilenceBody("未验证", "apps", "", -time.Minute, time.Hour), admin)
	if status != 403 {
		t.Fatalf("silence create without step-up=%d %s", status, message)
	}

	// Scope admission: an unknown cluster can never be silenced, and a
	// canonical id of another tenant cannot enter the scope.
	unknownBody := seedSilenceBody("未知集群", "apps", "", -time.Minute, time.Hour)
	unknownBody["clusterUid"] = "cluster-not-registered"
	prove(http.MethodPost, "/api/v1/admin/silences", unknownBody)
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/silences", unknownBody, admin)
	if status != 400 || !strings.Contains(message, "unknown to this tenant") {
		t.Fatalf("unknown-cluster silence=%d %s", status, message)
	}
	foreignBody := seedSilenceBody("越权资源", "apps", foreignCanonical, -time.Minute, time.Hour)
	prove(http.MethodPost, "/api/v1/admin/silences", foreignBody)
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/silences", foreignBody, admin)
	if status != 400 {
		t.Fatalf("foreign-canonical silence=%d %s", status, message)
	}

	// Ownership, channel and route for the dispatch chain under test. The
	// owned resources must exist as observed entities before a service can
	// claim them.
	ownedStables := []string{"uid-silence-a", "uid-silence-b", "uid-silence-c", "uid-silence-d", "uid-silence-e", "uid-link-h", "uid-link-i", "uid-link-k", "uid-link-j"}
	canonicals := map[string]string{}
	for _, stable := range ownedStables {
		canonicals[stable] = canonicalFor(stable)
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_entities(tenant_id,canonical_id,cluster_id,kind,namespace,name,metadata,observed_at) VALUES($1,$2,$3,'Pod','apps',$4,'{}',clock_timestamp())`, bound.TenantID, canonicals[stable], clusterIDForTenant(t, db, bound.TenantID), stable); err != nil {
			t.Fatal(err)
		}
	}
	serviceResources := make([]string, 0, len(ownedStables))
	for _, stable := range ownedStables {
		serviceResources = append(serviceResources, canonicals[stable])
	}
	serviceBody := map[string]any{"clusterUid": bound.ClusterUID, "name": "静默验收服务", "environment": "生产", "team": "平台组", "resourceCanonicalIds": serviceResources, "responsibleUserIds": []string{foundation.ownerID.String()}}
	var reply map[string]any
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/business-services", serviceBody, &foundation.operator, uuid.NewString())
	if status != 201 {
		t.Fatalf("silence service create=%d %s", status, message)
	}
	serviceID := mfaData(t, reply)["serviceId"].(string)
	channelBody := map[string]any{"name": "静默隔离接收端", "endpoint": ok.URL + "/hook"}
	prove(http.MethodPost, "/api/v1/admin/notification-channels", channelBody)
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-channels", channelBody, admin)
	if status != 201 {
		t.Fatalf("silence channel create=%d %s", status, message)
	}
	channelOK := mfaData(t, reply)["channelId"].(string)
	routeBody := map[string]any{"serviceId": serviceID, "channelId": channelOK, "severity": []string{"warning", "critical"}}
	prove(http.MethodPost, "/api/v1/admin/notification-routes", routeBody)
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/notification-routes", routeBody, admin)
	if status != 201 {
		t.Fatalf("silence route create=%d %s", status, message)
	}

	// A short active window suppresses exactly the matching (incident, route)
	// pair; resource and namespace mismatches keep dispatching.
	silenceACreated := time.Now().UTC()
	silenceA, _ := createSilence("维护窗口A", "apps", canonicals["uid-silence-a"], -30*time.Second, 45*time.Second)
	incidentA := seedIncident("uid-silence-a", "apps", "rule-a", "fam-a")
	incidentB := seedIncident("uid-silence-b", "apps", "rule-b", "fam-b")
	runPass()
	if got := receipts(incidentA); got != 0 {
		t.Fatalf("silenced incident dispatched a receipt: %d", got)
	}
	if got := receipts(incidentB); got != 1 {
		t.Fatalf("resource-mismatch incident was suppressed: %d", got)
	}
	if got := suppressionRows("silence_id=(SELECT silence_id FROM platform.notification_silences WHERE tenant_id=$1 AND name='维护窗口A') AND incident_id=$2 AND route_id IS NOT NULL", incidentA); got != 1 {
		t.Fatalf("suppression trace rows=%d", got)
	}
	status, reply, message = client.do(t, http.MethodGet, "/api/v1/admin/notification-suppressions?incidentId="+incidentA.String(), nil, admin)
	suppressionPage, _ := reply["data"].([]any)
	firstSuppression, _ := suppressionPage[0].(map[string]any)
	if status != 200 || len(suppressionPage) != 1 || firstSuppression["silenceId"] != silenceA || firstSuppression["routeId"] == nil {
		t.Fatalf("suppression lookup=%d rows=%d %s", status, len(suppressionPage), message)
	}

	// A namespace-scoped silence must not swallow incidents of other
	// namespaces on the same cluster; a pending window matches nothing yet.
	createSilence("其他命名空间窗口", "vault", "", -time.Minute, 40*time.Minute)
	createSilence("未开始窗口", "apps", canonicals["uid-silence-d"], 15*time.Minute, 30*time.Minute)
	incidentC := seedIncident("uid-silence-c", "apps", "rule-c", "fam-c")
	incidentD := seedIncident("uid-silence-d", "apps", "rule-d", "fam-d")
	runPass()
	for name, incident := range map[string]uuid.UUID{"ns-mismatch": incidentC, "pending": incidentD} {
		if got := receipts(incident); got != 1 {
			t.Fatalf("%s incident receipts=%d", name, got)
		}
	}

	// An explicit retry inside an active window is denied with a named
	// reference, the same key replays the stored denial and nothing is sent.
	incidentE := seedIncident("uid-silence-e", "apps", "rule-e", "fam-e")
	runPass()
	if got := receipts(incidentE); got != 1 {
		t.Fatalf("baseline incident receipts=%d", got)
	}
	var deliveryE string
	if err := db.QueryRowContext(ctx, `SELECT delivery_id::text FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, incidentE).Scan(&deliveryE); err != nil {
		t.Fatal(err)
	}
	silenceE, _ := createSilence("重试静默", "apps", canonicals["uid-silence-e"], -time.Second, 40*time.Minute)
	retryPath := "/api/v1/admin/notification-deliveries/" + deliveryE + ":retry"
	prove(http.MethodPost, retryPath, nil)
	deniedKey := uuid.NewString()
	status, _, message = client.do(t, http.MethodPost, retryPath, nil, admin, deniedKey)
	if status != 409 || !strings.Contains(message, "silence/重试静默") || !strings.Contains(message, "SILENCE_ACTIVE") {
		t.Fatalf("retry inside silence=%d %s", status, message)
	}
	status, _, messageReplay := client.do(t, http.MethodPost, retryPath, nil, admin, deniedKey)
	if status != 409 || messageReplay != message {
		t.Fatalf("denial replay diverged=%d %s / %s", status, messageReplay, message)
	}
	if got := receipts(incidentE); got != 1 {
		t.Fatalf("denied retry still delivered: receipts=%d", got)
	}
	// Ending the window lets a fresh retry through; ending is terminal.
	endPath := "/api/v1/admin/silences/" + silenceE + ":end"
	prove(http.MethodPost, endPath, map[string]any{"expectedRevision": 1})
	status, reply, message = client.do(t, http.MethodPost, endPath, map[string]any{"expectedRevision": 1}, admin, uuid.NewString())
	if status != 200 || mfaData(t, reply)["status"] != "ended" {
		t.Fatalf("silence end=%d %s", status, message)
	}
	prove(http.MethodPost, retryPath, nil)
	status, reply, message = client.do(t, http.MethodPost, retryPath, nil, admin, uuid.NewString())
	if status != 200 || int(mfaData(t, reply)["attempt"].(float64)) != 2 || mfaData(t, reply)["state"] != "delivered" {
		t.Fatalf("retry after silence end=%d %s", status, message)
	}

	// Revision concurrency and replay-safe writes.
	silenceF, revisionF := createSilence("修订窗口F", "apps", canonicalFor("uid-none-f"), -time.Second, 40*time.Minute)
	patchPath := "/api/v1/admin/silences/" + silenceF
	patchBody := map[string]any{"expectedRevision": revisionF, "endsAt": time.Now().UTC().Add(41 * time.Minute).Format(time.RFC3339Nano)}
	prove(http.MethodPatch, patchPath, patchBody)
	status, reply, message = client.do(t, http.MethodPatch, patchPath, patchBody, admin, uuid.NewString())
	if status != 200 || int64(mfaData(t, reply)["revision"].(float64)) != revisionF+1 {
		t.Fatalf("silence patch=%d %s", status, message)
	}
	staleBody := map[string]any{"expectedRevision": revisionF, "endsAt": time.Now().UTC().Add(42 * time.Minute).Format(time.RFC3339Nano)}
	prove(http.MethodPatch, patchPath, staleBody)
	status, _, _ = client.do(t, http.MethodPatch, patchPath, staleBody, admin, uuid.NewString())
	if status != 409 {
		t.Fatalf("stale silence patch=%d", status)
	}
	endF := map[string]any{"expectedRevision": revisionF + 1}
	endKey := uuid.NewString()
	prove(http.MethodPost, "/api/v1/admin/silences/"+silenceF+":end", endF)
	status, reply, message = client.do(t, http.MethodPost, "/api/v1/admin/silences/"+silenceF+":end", endF, admin, endKey)
	if status != 200 || mfaData(t, reply)["status"] != "ended" {
		t.Fatalf("silence F end=%d %s", status, message)
	}
	status, replyReplay, _ := client.do(t, http.MethodPost, "/api/v1/admin/silences/"+silenceF+":end", endF, admin, endKey)
	if status != 200 || mfaData(t, replyReplay)["silenceId"] != silenceF {
		t.Fatalf("end replay=%d", status)
	}
	var endCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_silences WHERE tenant_id=$1 AND silence_id=$2 AND status='ended' AND ended_at IS NOT NULL`, bound.TenantID, silenceF).Scan(&endCount); err != nil || endCount != 1 {
		t.Fatalf("ended silence rows=%d: %v", endCount, err)
	}
	// Duplicate submission: the same create key replays the stored view
	// without a second row.
	dupBody := seedSilenceBody("维护窗口A", "apps", "", -time.Minute, time.Hour)
	prove(http.MethodPost, "/api/v1/admin/silences", dupBody)
	dupKey := uuid.NewString()
	status, _, message = client.do(t, http.MethodPost, "/api/v1/admin/silences", dupBody, admin, dupKey)
	if status != 409 {
		t.Fatalf("duplicate name create=%d %s", status, message)
	}
	freshBody := seedSilenceBody("重放窗口G", "apps", canonicalFor("uid-none-g"), -time.Minute, time.Hour)
	freshKey := uuid.NewString()
	prove(http.MethodPost, "/api/v1/admin/silences", freshBody)
	status, reply, _ = client.do(t, http.MethodPost, "/api/v1/admin/silences", freshBody, admin, freshKey)
	if status != 201 {
		t.Fatalf("replay-window create=%d", status)
	}
	silenceG := mfaData(t, reply)["silenceId"].(string)
	status, replyReplay, _ = client.do(t, http.MethodPost, "/api/v1/admin/silences", freshBody, admin, freshKey)
	if status != 201 || mfaData(t, replyReplay)["silenceId"] != silenceG {
		t.Fatalf("create replay=%d", status)
	}
	var silenceRows int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_silences WHERE tenant_id=$1 AND name='重放窗口G'`, bound.TenantID).Scan(&silenceRows); err != nil || silenceRows != 1 {
		t.Fatalf("duplicate create produced %d rows: %v", silenceRows, err)
	}
	// Concurrent revisions: exactly one of two racing patches wins.
	silenceF2, revisionF2 := createSilence("并发窗口F2", "apps", canonicalFor("uid-none-f2"), -time.Second, 40*time.Minute)
	f2Path := "/api/v1/admin/silences/" + silenceF2
	bodies := []map[string]any{
		{"expectedRevision": revisionF2, "endsAt": time.Now().UTC().Add(50 * time.Minute).Format(time.RFC3339Nano)},
		{"expectedRevision": revisionF2, "endsAt": time.Now().UTC().Add(51 * time.Minute).Format(time.RFC3339Nano)},
	}
	challenges := make([]string, 2)
	for i, body := range bodies {
		prove(http.MethodPatch, f2Path, body)
		challenges[i] = admin.stepUpChallenge
	}
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i, body := range bodies {
		wg.Add(1)
		go func(index int, payload map[string]any, challenge string) {
			defer wg.Done()
			session := *admin
			session.stepUpChallenge = challenge
			status, _, _ := client.do(t, http.MethodPatch, f2Path, payload, &session, uuid.NewString())
			results[index] = status
		}(i, body, challenges[i])
	}
	wg.Wait()
	if !((results[0] == 200 && results[1] == 409) || (results[0] == 409 && results[1] == 200)) {
		t.Fatalf("concurrent patches produced %v", results)
	}

	// Expiry: once the short window of incident A has passed, the pending
	// notification dispatches late and the suppression trace stays readable.
	if wait := time.Until(silenceACreated.Add(46 * time.Second)); wait > 0 {
		time.Sleep(wait)
	}
	runPass()
	if got := receipts(incidentA); got != 1 {
		t.Fatalf("expired silence did not resume dispatch: receipts=%d", got)
	}
	if got := suppressionRows("silence_id=(SELECT silence_id FROM platform.notification_silences WHERE tenant_id=$1 AND name='维护窗口A') AND incident_id=$2", incidentA); got != 1 {
		t.Fatalf("post-expiry suppression trace rows=%d", got)
	}
	for name, incident := range map[string]uuid.UUID{"b": incidentB, "c": incidentC, "d": incidentD} {
		if got := receipts(incident); got != 1 {
			t.Fatalf("late pass re-dispatched %s: receipts=%d", name, got)
		}
	}

	// Alert-rule links: active links change nothing; a disabled link
	// suppresses new dispatch for its rule, scoped, with trace, and
	// re-enabling resumes on the next pass.
	incidentH := seedIncident("uid-link-h", "apps", "noisy-rule", "fam-noise")
	runPass()
	if got := receipts(incidentH); got != 1 {
		t.Fatalf("baseline rule incident receipts=%d", got)
	}
	linkPath := "/api/v1/admin/alert-rule-links"
	linkBody := map[string]any{"name": "噪音规则关联", "matchMode": "rule_id", "ruleIdentity": "noisy-rule", "clusterUid": bound.ClusterUID, "namespace": "apps"}
	prove(http.MethodPost, linkPath, linkBody)
	status, reply, message = client.do(t, http.MethodPost, linkPath, linkBody, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("rule link create=%d %s", status, message)
	}
	linkL1 := mfaData(t, reply)["ruleLinkId"].(string)
	disableBody := map[string]any{"expectedRevision": int64(1), "status": "disabled"}
	prove(http.MethodPatch, linkPath+"/"+linkL1, disableBody)
	status, reply, _ = client.do(t, http.MethodPatch, linkPath+"/"+linkL1, disableBody, admin, uuid.NewString())
	if status != 200 || mfaData(t, reply)["status"] != "disabled" {
		t.Fatalf("rule link disable=%d", status)
	}
	incidentI := seedIncident("uid-link-i", "apps", "noisy-rule", "fam-noise")
	incidentK := seedIncident("uid-link-k", "apps", "rule-k", "fam-k")
	runPass()
	if got := receipts(incidentI); got != 0 {
		t.Fatalf("disabled-link incident dispatched: receipts=%d", got)
	}
	if got := receipts(incidentK); got != 1 {
		t.Fatalf("rule-mismatch incident was suppressed: receipts=%d", got)
	}
	linkL1ID, _ := uuid.Parse(linkL1)
	if got := suppressionRows("incident_id=$2 AND rule_link_id=$3", incidentI, linkL1ID); got != 1 {
		t.Fatalf("rule-link suppression trace rows=%d", got)
	}
	enableBody := map[string]any{"expectedRevision": int64(2), "status": "active"}
	prove(http.MethodPatch, linkPath+"/"+linkL1, enableBody)
	status, reply, _ = client.do(t, http.MethodPatch, linkPath+"/"+linkL1, enableBody, admin, uuid.NewString())
	if status != 200 {
		t.Fatalf("rule link enable=%d", status)
	}
	linkRevision := int64(mfaData(t, reply)["revision"].(float64))
	runPass()
	if got := receipts(incidentI); got != 1 {
		t.Fatalf("re-enabled link did not resume dispatch: receipts=%d", got)
	}
	// Family mode suppresses on ruleFamily within its scope.
	familyBody := map[string]any{"name": "规则族关联", "matchMode": "rule_family", "ruleIdentity": "fam-x", "clusterUid": bound.ClusterUID}
	prove(http.MethodPost, linkPath, familyBody)
	status, reply, _ = client.do(t, http.MethodPost, linkPath, familyBody, admin, uuid.NewString())
	if status != 201 {
		t.Fatalf("family link create=%d", status)
	}
	linkL3 := mfaData(t, reply)["ruleLinkId"].(string)
	prove(http.MethodPatch, linkPath+"/"+linkL3, disableBody)
	status, _, _ = client.do(t, http.MethodPatch, linkPath+"/"+linkL3, disableBody, admin, uuid.NewString())
	if status != 200 {
		t.Fatalf("family link disable=%d", status)
	}
	incidentJ := seedIncident("uid-link-j", "apps", "rule-unique-j", "fam-x")
	runPass()
	if got := receipts(incidentJ); got != 0 {
		t.Fatalf("family-suppressed incident dispatched: receipts=%d", got)
	}
	prove(http.MethodPatch, linkPath+"/"+linkL3, enableBody)
	status, _, _ = client.do(t, http.MethodPatch, linkPath+"/"+linkL3, enableBody, admin, uuid.NewString())
	if status != 200 {
		t.Fatalf("family link enable=%d", status)
	}
	runPass()
	if got := receipts(incidentJ); got != 1 {
		t.Fatalf("family link re-enable did not resume: receipts=%d", got)
	}
	// A disabled link also blocks explicit retries of existing receipts,
	// symmetric with the silence denial. Incident I carries the linked rule.
	disableAgain := map[string]any{"expectedRevision": linkRevision, "status": "disabled"}
	prove(http.MethodPatch, linkPath+"/"+linkL1, disableAgain)
	status, _, _ = client.do(t, http.MethodPatch, linkPath+"/"+linkL1, disableAgain, admin, uuid.NewString())
	if status != 200 {
		t.Fatalf("rule link re-disable=%d", status)
	}
	var deliveryI string
	if err := db.QueryRowContext(ctx, `SELECT delivery_id::text FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, incidentI).Scan(&deliveryI); err != nil {
		t.Fatal(err)
	}
	retryIPath := "/api/v1/admin/notification-deliveries/" + deliveryI + ":retry"
	prove(http.MethodPost, retryIPath, nil)
	status, _, message = client.do(t, http.MethodPost, retryIPath, nil, admin, uuid.NewString())
	if status != 409 || !strings.Contains(message, "SILENCE_ACTIVE") {
		t.Fatalf("retry under disabled link=%d %s", status, message)
	}

	// The silence and rule-link decisions are audited.
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type IN('notification_silence.created','notification_silence.updated','notification_silence.ended','notification_rule_link.created','notification_rule_link.updated')`, bound.TenantID).Scan(&audits); err != nil || audits < 10 {
		t.Fatalf("silence audit rows=%d: %v", audits, err)
	}
	t.Log("silence closure: scope admission; match/mismatch; pending boundary; expiry resumes with trace; retry denied with named reference; revision race one-winner; duplicate submission replay-safe; rule-link disable/enable gates new dispatch; audits present; existing receipts untouched")
}

func TestReviewSuppressionAfterFindingReplacement(t *testing.T) {
	ctx, db, workerPool, bound := sp05DatabaseTimed(t, 2*time.Minute)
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
	receiver := isolatedReceiver(t, &sync.Map{}, func(w http.ResponseWriter) { w.WriteHeader(200) })
	protector := &fixtureModelProtector{}
	allowed := func(host string) bool { return strings.Trim(host, "[]") == "127.0.0.1" }
	client := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: receiverRoots(t)}}}
	apiService, err := notification.NewService(apiPool, modelconnection.SealerFromProtector(protector), allowed, client)
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := notification.NewService(workerPool, modelconnection.SealerFromProtector(protector), allowed, client)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: bound.TenantID, Subject: "review-admin"}
	canonicalFor := func(stable string) string {
		return resource.CanonicalID{Domain: "k8s", Tenant: bound.TenantID.String(), Scope: bound.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: stable}.String()
	}
	seedIncident := func(stable, namespace, ruleID, ruleFamily string) uuid.UUID {
		t.Helper()
		now := time.Now().UTC()
		findingID := uuid.New()
		incidentID := uuid.New()
		envelope := finding.Envelope{SchemaVersion: "finding-envelope/v2", EventID: findingID.String(), IdempotencyKey: findingID.String(), ResourceCanonicalID: canonicalFor(stable), Namespace: namespace, RuleID: ruleID, RuleFamily: ruleFamily, NormalizedSymptom: "silence-fixture-" + stable, OccurrenceID: findingID.String(), StartsAt: now.Add(-time.Minute), ObservedAt: now, TimeReliable: true, State: "firing", Severity: "warning", Payload: json.RawMessage(`{}`), EvidenceRefs: []string{}}
		if err := envelope.Validate(bound.TenantID.String(), sourceIDForTenant(t, db, bound.TenantID).String(), bound.ClusterUID); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(envelope)
		fingerprint := "sha256:" + strings.Repeat(strings.ReplaceAll(stable, "-", ""), 8)[:64]
		if _, err := db.ExecContext(ctx, `INSERT INTO finding.records(tenant_id,finding_id,source_id,cluster_id,schema_version,event_id,payload,observed_at,resource_canonical_id,namespace,cluster_uid,lifecycle_state) VALUES($1,$2,$3,$4,'finding-envelope/v2',$5,$6,$7,$8,$9,$10,'firing')`, bound.TenantID, findingID, sourceIDForTenant(t, db, bound.TenantID), clusterIDForTenant(t, db, bound.TenantID), findingID.String(), raw, now, canonicalFor(stable), namespace, bound.ClusterUID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO incident.records(tenant_id,incident_id,state,resource_canonical_id,namespace,cluster_uid,fingerprint,policy_version) VALUES($1,$2,'open',$3,$4,$5,$6,'fixture/v1')`, bound.TenantID, incidentID, canonicalFor(stable), namespace, bound.ClusterUID, fingerprint); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO incident.finding_links(tenant_id,incident_id,finding_id) VALUES($1,$2,$3)`, bound.TenantID, incidentID, findingID); err != nil {
			t.Fatal(err)
		}
		return incidentID
	}
	incident := seedIncident("uid-review-suppression", "apps", "old-rule", "review-family")
	serviceID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,ARRAY['apps'],'review-service','test','test','review','review')`, bound.TenantID, serviceID, bound.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) VALUES($1,$2,$3,'apps','review-pod','Pod')`, bound.TenantID, serviceID, canonicalFor("uid-review-suppression")); err != nil {
		t.Fatal(err)
	}
	channel, err := apiService.CreateChannel(ctx, actor, "review-channel", receiver.URL+"/hook")
	if err != nil {
		t.Fatal(err)
	}
	_, err = apiService.CreateRoute(ctx, actor, serviceID, channel.ChannelID, []string{"warning"})
	if err != nil {
		t.Fatal(err)
	}
	link, err := apiService.CreateRuleLink(ctx, actor, notification.RuleLinkInput{Name: "review-link", MatchMode: "rule_id", RuleIdentity: "old-rule", ClusterUID: bound.ClusterUID})
	if err != nil {
		t.Fatal(err)
	}
	_, err = apiService.UpdateRuleLink(ctx, actor, link.RuleLinkID, 1, "disabled")
	if err != nil {
		t.Fatal(err)
	}
	if err = dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
		t.Fatal(err)
	}
	var traces int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_suppressions WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, incident).Scan(&traces); err != nil || traces != 1 {
		t.Fatalf("setup missing suppression: %d %v", traces, err)
	}
	second := seedIncident("uid-review-new-rule", "apps", "new-rule", "review-family")
	if _, err = db.ExecContext(ctx, `UPDATE incident.finding_links SET incident_id=$3 WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, second, incident); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE finding.records SET lifecycle_state='resolved',payload=jsonb_set(payload,'{state}','"resolved"') WHERE tenant_id=$1 AND payload->>'ruleId'='old-rule'`, bound.TenantID); err != nil {
		t.Fatal(err)
	}
	if err = dispatcher.RunPass(ctx, tenantsFromPool(t, ctx, workerPool)); err != nil {
		t.Fatal(err)
	}
	var receipts int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2`, bound.TenantID, incident).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 {
		t.Fatalf("old rule is resolved and only unmatched new rule is firing, but historical suppression still blocks dispatch: receipts=%d", receipts)
	}
}
