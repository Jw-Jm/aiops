package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/analytics"
	"ops-platform/internal/app"
	"ops-platform/internal/archive"
	"ops-platform/internal/assistant"
	"ops-platform/internal/auth"
	platformcrypto "ops-platform/internal/crypto"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/integrations/openbao"
	"ops-platform/internal/integrations/s3"
	"ops-platform/internal/observability"
	"ops-platform/internal/resource"
	"ops-platform/internal/source"
)

// The five-case Kubernetes corpus is an explicit protocol fixture; the worker,
// lease CAS, projections, signed reads, Victoria stores and model are real code.
func assistantReadKubernetes(t *testing.T, b source.BoundSourceContext) (app.SP04Cluster, []string) {
	t.Helper()
	var suite struct{ Cases []assistantEvaluationCase }
	raw, err := os.ReadFile("../fixtures/assistant/evaluation/acceptance-v1.json")
	if err != nil || json.Unmarshal(raw, &suite) != nil {
		t.Fatal("frozen corpus unavailable")
	}
	namespaces := []string{"read-fixture", "outside-eval"}
	objects := []map[string]any{}
	for _, c := range suite.Cases {
		ns := c.Namespace + "-r1"
		namespaces = append(namespaces, ns)
		kind := c.Kind
		if kind == "" {
			kind = "Pod"
		}
		metadata := map[string]any{"name": "eval-target", "uid": c.ID + "-" + ns, "resourceVersion": "1", "creationTimestamp": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
		object := map[string]any{"apiVersion": "v1", "kind": kind, "metadata": metadata}
		if kind == "Node" {
			object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "False", "reason": "ControlledNotReady"}}}
		} else {
			metadata["namespace"] = ns
			object["spec"] = map[string]any{"nodeName": "eval-target", "containers": []any{map[string]any{"name": "app", "image": "controlled-fixture"}}}
			object["status"] = map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "False"}}, "containerStatuses": []any{map[string]any{"name": "app", "ready": false, "restartCount": 3, "state": map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}}, "lastState": map[string]any{"terminated": map[string]any{"exitCode": 1, "reason": "Error"}}}}}
		}
		objects = append(objects, object)
	}
	epoch := time.Now()
	version := func() string {
		if os.Getenv("OPS_ASSISTANT_HISTORY_INTEGRITY") == "1" {
			return strconv.FormatInt(int64(time.Since(epoch)/(10*time.Second))+1, 10)
		}
		return "1"
	}
	snapshotItems := func(kind, ns, rv string) []map[string]any {
		items := []map[string]any{}
		for _, object := range objects {
			m := object["metadata"].(map[string]any)
			if object["kind"] == kind && (ns == "" || m["namespace"] == ns) {
				raw, _ := json.Marshal(object)
				var copy map[string]any
				json.Unmarshal(raw, &copy)
				copy["metadata"].(map[string]any)["resourceVersion"] = rv
				items = append(items, copy)
			}
		}
		return items
	}
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"EdDSA","typ":"JWT"}`))
	payload, _ := json.Marshal(map[string]any{"sub": "system:serviceaccount:read-fixture:collector", "aud": []string{"controlled-kubernetes-fixture"}, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
	signed := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	collectorToken := signed + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(signingKey, []byte(signed)))
	var mu sync.Mutex
	lease := map[string]any{"apiVersion": "coordination.k8s.io/v1", "kind": "Lease", "metadata": map[string]any{"name": "graph", "namespace": "read-fixture", "uid": uuid.NewString(), "resourceVersion": "1", "annotations": map[string]any{"ops.platform/owner-epoch": "0"}}, "spec": map[string]any{}}
	revision := 1
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+collectorToken {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if sp04PermissionProtocolReply(w, r, "read-fixture", "graph") {
			return
		}
		if strings.Contains(r.URL.Path, "/leases/") {
			mu.Lock()
			defer mu.Unlock()
			if r.Method == "PUT" {
				var next map[string]any
				if json.NewDecoder(r.Body).Decode(&next) != nil {
					w.WriteHeader(400)
					return
				}
				m, _ := next["metadata"].(map[string]any)
				old := lease["metadata"].(map[string]any)
				if m["resourceVersion"] != old["resourceVersion"] || m["uid"] != old["uid"] {
					w.WriteHeader(409)
					return
				}
				revision++
				m["resourceVersion"] = strconv.Itoa(revision)
				lease = next
			} else if r.Method != "GET" {
				w.WriteHeader(405)
				return
			}
			json.NewEncoder(w).Encode(lease)
			return
		}
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == "/version" {
			json.NewEncoder(w).Encode(map[string]string{"gitVersion": "v1.35.0"})
			return
		}
		kind := ""
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		plural := parts[len(parts)-1]
		for _, gvr := range kubernetes.CoreRequiredGVRs() {
			if plural == gvr.Resource {
				kind = gvr.Kind
			}
		}

		ns := ""
		for i := 0; i+1 < len(parts); i++ {
			if parts[i] == "namespaces" {
				ns = parts[i+1]
			}
		}
		rv := version()
		items := snapshotItems(kind, ns, rv)
		enc := json.NewEncoder(w)
		if r.URL.Query().Get("watch") == "true" {
			for _, o := range items {
				enc.Encode(map[string]any{"type": "ADDED", "object": o})
			}
			bookmark := map[string]any{"type": "BOOKMARK", "object": map[string]any{"apiVersion": "v1", "kind": kind, "metadata": map[string]any{"resourceVersion": rv, "annotations": map[string]string{"k8s.io/initial-events-end": "true"}}}}
			enc.Encode(bookmark)
			w.(http.Flusher).Flush()
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-r.Context().Done():
					return
				case <-tick.C:
					next := version()
					if next != rv {
						for _, object := range snapshotItems(kind, ns, next) {
							if enc.Encode(map[string]any{"type": "MODIFIED", "object": object}) != nil {
								return
							}
						}
						rv = next
						bookmark["object"].(map[string]any)["metadata"].(map[string]any)["resourceVersion"] = rv
					}
					if enc.Encode(bookmark) != nil {
						return
					}
					w.(http.Flusher).Flush()
				}
			}
		}
		enc.Encode(map[string]any{"apiVersion": "v1", "kind": "List", "metadata": map[string]string{"resourceVersion": rv}, "items": items})
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	ca := filepath.Join(dir, "kube-ca.pem")
	token := filepath.Join(dir, "reader.token")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte(collectorToken), 0600); err != nil {
		t.Fatal(err)
	}
	return app.SP04Cluster{Tenant: b.TenantID.String(), ClusterUID: b.ClusterUID, SourceID: b.SourceID.String(), SourceRevision: 1, BackendLogicalID: "sp05-native", Endpoint: server.URL, CAFile: ca, TokenFile: token, LeaseNamespace: "read-fixture", LeaseName: "graph", Namespaces: namespaces, ClusterWatch: true}, namespaces
}

func assistantReadSourceRuntime(t *testing.T, ctx context.Context, db *sql.DB, pool, apiPool *pgxpool.Pool, b *source.BoundSourceContext, bao *openbao.Client) *httpapi.SP04Handlers {
	t.Helper()
	cluster, namespaces := assistantReadKubernetes(t, *b)
	mapping := datascope.Mapping{Scopes: map[string][]string{"cluster": {b.ClusterUID}, "namespace": namespaces}}
	encoded, _ := json.Marshal(mapping)
	if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET data_scope_mapping=$3 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID, encoded); err != nil {
		t.Fatal(err)
	}
	wc, ac := sp04RuntimeTLS(t, "sp06-test")
	wc.Clusters = []app.SP04Cluster{cluster}
	if os.Getenv("OPS_ASSISTANT_READ_ORBSTACK") == "1" {
		live := assistantReadLiveKubernetes(t, ctx, db, *b)
		wc.Clusters = append(wc.Clusters, live)
	}
	now := time.Now().UTC()
	from, to := now.Add(-time.Hour), now.Add(10*time.Minute)
	metricURL, logURL := os.Getenv("OPS_ASSISTANT_TEST_METRICS_URL"), os.Getenv("OPS_ASSISTANT_TEST_LOGS_URL")
	if metricURL == "" || logURL == "" {
		t.Fatal("owned Victoria stores required")
	}
	// Only this random tenant's labelled corpus is ingested. Out-of-scope rows
	// are retained to prove that filtering is not merely a clean-data artifact.
	ingest := func(endpoint, content, body string) {
		t.Helper()
		pass, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(pass, "POST", endpoint, strings.NewReader(body))
		req.Header.Set("Content-Type", content)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 200 && res.StatusCode != 204 {
			t.Fatalf("owned source ingest=%d", res.StatusCode)
		}
	}
	var metrics, logs strings.Builder
	raw, _ := os.ReadFile("../fixtures/assistant/evaluation/acceptance-v1.json")
	var suite struct{ Cases []assistantEvaluationCase }
	json.Unmarshal(raw, &suite)
	for _, c := range suite.Cases {
		ns := c.Namespace + "-r1"
		uid := c.ID + "-" + ns
		for tick := from; !tick.After(now); tick = tick.Add(30 * time.Second) {
			if c.Kind == "Node" {
				fmt.Fprintf(&metrics, "kube_node_status_condition{tenant=%q,cluster=%q,uid=%q,condition=\"Ready\",status=\"true\"} 0 %d\n", b.TenantID, b.ClusterUID, uid, tick.UnixMilli())
				continue
			}
			for metric, value := range map[string]float64{"container_cpu_usage_seconds_total": 20, "container_memory_working_set_bytes": 1024, "kube_pod_container_status_restarts_total": 3, "kube_pod_status_phase": 1} {
				fmt.Fprintf(&metrics, "%s{tenant=%q,cluster=%q,namespace=%q,uid=%q,container=\"app\",phase=\"Running\"} %g %d\n", metric, b.TenantID, b.ClusterUID, ns, uid, value, tick.UnixMilli())
			}
			line, _ := json.Marshal(map[string]any{"_time": tick.Format(time.RFC3339Nano), "_msg": "controlled observation: application exited with code 1; root cause not established", "tenant": b.TenantID.String(), "cluster": b.ClusterUID, "namespace": ns, "uid": uid, "level": "error"})
			logs.Write(line)
			logs.WriteByte('\n')
		}
	}
	ingest(metricURL+"/api/v1/import/prometheus", "text/plain", metrics.String())
	ingest(logURL+"/insert/jsonline?_stream_fields=tenant,cluster,namespace,uid", "application/stream+json", logs.String())
	corpusPath := filepath.Join(filepath.Dir(os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT")), "controlled-telemetry.jsonl")
	recordCorpus := func(at time.Time, m, l string) {
		if os.Getenv("OPS_ASSISTANT_HISTORY_INTEGRITY") != "1" {
			return
		}
		file, err := os.OpenFile(corpusPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewEncoder(file).Encode(map[string]any{"fixtureOnly": true, "observedAt": at, "metrics": m, "logs": l})
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	recordCorpus(now, metrics.String(), logs.String())
	publishFixture := func(at time.Time) {
		var m, l strings.Builder
		for _, c := range suite.Cases {
			ns := c.Namespace + "-r1"
			uid := c.ID + "-" + ns
			if c.Kind == "Node" {
				fmt.Fprintf(&m, "kube_node_status_condition{tenant=%q,cluster=%q,uid=%q,condition=\"Ready\",status=\"true\"} 0 %d\n", b.TenantID, b.ClusterUID, uid, at.UnixMilli())
				continue
			}
			for name, value := range map[string]float64{"container_cpu_usage_seconds_total": 20, "container_memory_working_set_bytes": 1024, "kube_pod_container_status_restarts_total": 3, "kube_pod_status_phase": 1} {
				fmt.Fprintf(&m, "%s{tenant=%q,cluster=%q,namespace=%q,uid=%q,container=\"app\",phase=\"Running\"} %g %d\n", name, b.TenantID, b.ClusterUID, ns, uid, value, at.UnixMilli())
			}
			raw, _ := json.Marshal(map[string]any{"_time": at.Format(time.RFC3339Nano), "_msg": "controlled observation: application exited with code 1; root cause not established", "tenant": b.TenantID.String(), "cluster": b.ClusterUID, "namespace": ns, "uid": uid, "level": "error"})
			l.Write(raw)
			l.WriteByte('\n')
		}
		ingest(metricURL+"/api/v1/import/prometheus", "text/plain", m.String())
		ingest(logURL+"/insert/jsonline?_stream_fields=tenant,cluster,namespace,uid", "application/stream+json", l.String())
		recordCorpus(at, m.String(), l.String())
	}

	for _, entry := range []struct {
		kind, url string
		datasets  []string
	}{{"victoriametrics", metricURL, []string{"metrics.pod-cpu", "metrics.pod-memory", "metrics.pod-restarts", "metrics.pod-phase", "metrics.node-ready"}}, {"victorialogs", logURL, []string{"logs.records"}}} {
		sid := uuid.New()
		bm := mapping
		bm.RequiredLabels = map[string]string{"tenant": b.TenantID.String()}
		binding := evidence.Binding{SourceType: entry.kind, Tenant: b.TenantID.String(), SourceID: sid.String(), Revision: 1, BackendLogicalID: "owned-read-" + entry.kind, Endpoint: entry.url, SourceRetentionSeconds: 86400, ScopeMapping: bm}
		mb, _ := json.Marshal(bm)
		if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_registrations(tenant_id,source_id,cluster_id,source_type,instance_key,auth_ref,backend_logical_id,data_scope_mapping) VALUES($1,$2,$3,$4,$4,'openbao://isolated/read-source',$5,$6)`, b.TenantID, sid, b.ClusterID, entry.kind, binding.BackendLogicalID, mb); err != nil {
			t.Fatal(err)
		}
		catalog, _ := analytics.Catalog()
		qualifications := []analytics.Qualification{}
		for _, d := range catalog.Datasets {
			for _, id := range entry.datasets {
				if d.ID == id {
					for _, op := range d.Operations {
						qualifications = append(qualifications, analytics.Qualification{DatasetID: id, Operation: op, SourceRevision: 1, BindingDigest: evidence.BindingScopeDigest(binding), EvidenceDigest: graph.ScopeDigest(map[string]any{"tenant": b.TenantID, "metrics": metrics.String(), "logs": logs.String()}), CollectorVersion: "owned-labelled-corpus/v1", CoverageFrom: from, CoverageTo: now, VerifiedUntil: to, MaxWindowSeconds: 3600})
					}
				}
			}
		}
		primary := resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: b.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: "zh-001-eval-query-r1"}.String()
		probe := evidence.Query{ResourceCanonicalID: primary, Namespace: "eval-query-r1", Template: "pod-restarts/v1", From: now.Add(-time.Minute), To: now, Limit: 100}
		if entry.kind == "victorialogs" {
			probe.Template = "resource-logs/v1"
		}
		wc.Sources = append(wc.Sources, app.SP04Source{Name: entry.kind, Binding: binding, AnalysisQualifications: qualifications, ScopeProbe: &probe})
	}
	bucket := "read-closure-" + uuid.NewString()[:8]
	fixture := newRoleTenantS3Fixture(t, []uuid.UUID{b.TenantID}, bucket)
	credentials, _ := os.ReadFile(fixture.CredentialFile)
	backend, err := s3.NewTenantClient(s3.Config{Endpoint: fixture.Endpoint, CACertBundle: fixture.CA, Bucket: bucket}, credentials)
	if err != nil {
		t.Fatal(err)
	}
	store, err := archive.NewStore(backend, 128<<10)
	if err != nil {
		t.Fatal(err)
	}
	protector, err := platformcrypto.NewTransitProtector(bao, "evidence-archive")
	if err != nil {
		t.Fatal(err)
	}
	archives := &evidence.ArchiveService{Pool: pool, Store: store, Protector: protector, BackendLogicalID: "read-closure-archive"}
	wc.ArchiveBackendLogicalID = archives.BackendLogicalID
	runtime, err := observability.NewRuntime(ctx, "assistant-read-closure")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runtime.Close(context.Background()) })
	t.Setenv("SP04_RUNTIME_FILE", sp04ConfigFile(t, wc))
	stop, err := app.StartSP04Worker(ctx, pool, archives, runtime)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	t.Setenv("SP04_RUNTIME_FILE", sp04ConfigFile(t, ac))
	h, err := app.NewSP04API(ctx, apiPool)
	if err != nil {
		t.Fatal(err)
	}
	h.SP05 = &httpapi.SP05Handlers{Pool: apiPool, Enabled: true, GraphAPI: h}
	scope, _ := json.Marshal(map[string]any{"clusterUids": []string{b.ClusterUID}, "namespaces": []string{}})
	reader := newNativeHoldAccount(t, ctx, db, apiPool, b.TenantID, "operator", string(scope))
	requestCtx := auth.WithRequestContext(reader.ctx, auth.RequestContext{TenantID: b.TenantID, Subject: reader.subject, Roles: []auth.Role{auth.Operator}, ClusterScopes: []uuid.UUID{b.ClusterID}, RequestID: uuid.NewString()})
	for n := 0; n < 220; n++ {
		var count int
		db.QueryRowContext(ctx, `SELECT count(*) FROM platform.resource_entities WHERE tenant_id=$1 AND name='eval-target'`, b.TenantID).Scan(&count)
		route, e := (graph.Repository{Pool: pool}).Load(ctx, b.TenantID.String(), b.ClusterUID)
		if e == nil && route.Epoch > 0 && count == len(suite.Cases) {
			req := httptest.NewRequest("GET", "/api/v1/resources?clusterUid="+b.ClusterUID+"&namespace=eval-query-r1", nil).WithContext(requestCtx)
			reply := httptest.NewRecorder()
			h.ServeHTTP(reply, req)
			var page struct {
				Meta struct {
					Freshness string `json:"freshness"`
				} `json:"meta"`
			}
			json.Unmarshal(reply.Body.Bytes(), &page)
			if reply.Code == http.StatusOK && page.Meta.Freshness == "fresh" {
				t.Log("read closure native signed resource read ready", "projected", count)
				if os.Getenv("OPS_ASSISTANT_HISTORY_INTEGRITY") == "1" {
					started := time.Now().UTC()
					until := started.Add(12 * time.Minute)
					progress := filepath.Join(filepath.Dir(os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT")), "history-progress.json")
					tick := time.NewTicker(5 * time.Second)
					for time.Now().Before(until) {
						select {
						case <-ctx.Done():
							tick.Stop()
							t.Fatal("history collection interrupted")
						case at := <-tick.C:
							publishFixture(at.UTC())
						}
						var checkpoints int
						db.QueryRowContext(ctx, `SELECT count(*) FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND collector_id IS NOT NULL`, b.TenantID).Scan(&checkpoints)
						raw, _ := json.Marshal(map[string]any{"phase": "warming", "startedAt": started, "observedThrough": time.Now().UTC(), "checkpoints": checkpoints, "fixtureOnly": true})
						if err := os.WriteFile(progress, append(raw, '\n'), 0644); err != nil {
							t.Fatal(err)
						}
					}
					tick.Stop()
					end := time.Now().UTC()
					publishFixture(end)
					corpus, err := os.ReadFile(corpusPath)
					if err != nil {
						t.Fatal(err)
					}
					stop()
					for i := range wc.Sources {
						for n := range wc.Sources[i].AnalysisQualifications {
							q := &wc.Sources[i].AnalysisQualifications[n]
							q.CoverageTo = end
							q.VerifiedUntil = time.Now().Add(10 * time.Minute)
							q.EvidenceDigest = graph.ScopeDigest(string(corpus))
						}
					}
					t.Setenv("SP04_RUNTIME_FILE", sp04ConfigFile(t, wc))
					stop, err = app.StartSP04Worker(ctx, pool, archives, runtime)
					if err != nil {
						t.Fatal(err)
					}
					for attempt := 0; attempt < 300; attempt++ {
						current, e := (graph.Repository{Pool: pool}).Load(ctx, b.TenantID.String(), b.ClusterUID)
						reply := httptest.NewRecorder()
						h.ServeHTTP(reply, httptest.NewRequest("GET", "/api/v1/resources?clusterUid="+b.ClusterUID+"&namespace=eval-query-r1", nil).WithContext(requestCtx))
						var page struct {
							Meta struct {
								Freshness string `json:"freshness"`
							} `json:"meta"`
						}
						json.Unmarshal(reply.Body.Bytes(), &page)
						if e == nil && current.Epoch > route.Epoch && reply.Code == 200 && page.Meta.Freshness == "fresh" {
							raw, _ := json.Marshal(map[string]any{"phase": "qualified", "startedAt": started, "observedThrough": end, "oldEpoch": route.Epoch, "newEpoch": current.Epoch, "corpusDigest": graph.ScopeDigest(string(corpus)), "fixtureOnly": true})
							os.WriteFile(progress, append(raw, '\n'), 0644)
							t.Log("history collector mature, epoch changed; actual checkpoint window retained")
							return h
						}
						time.Sleep(200 * time.Millisecond)
					}
					t.Fatal("history source did not requalify after collector handoff")
				}
				return h
			}
		}
		time.Sleep(200 * time.Millisecond)
	}

	t.Fatal("qualified source worker did not project the frozen corpus")
	return nil
}

// Resolve metadata through the same signed API that serves the UI, never from
// a fabricated revision or a direct database entity seed.
func assistantReadEntity(t *testing.T, h *httpapi.SP04Handlers, ctx context.Context, cluster, id string) graph.Result {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/resources/by-canonical-id?clusterUid="+url.QueryEscape(cluster)+"&canonicalId="+url.QueryEscape(id), nil).WithContext(ctx)
	reply := httptest.NewRecorder()
	h.ServeHTTP(reply, req)
	var result struct {
		Data graph.Result `json:"data"`
	}
	if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &result) != nil || len(result.Data.Nodes) != 1 || result.Data.Nodes[0].CanonicalID != id {
		t.Fatalf("signed resource resolution failed: status=%d body=%s", reply.Code, reply.Body.String())
	}
	return result.Data
}

// These are real native sessions and role rows, with no legacy bindings. Every
// refusal must carry an error rather than a successful empty collection.
func assistantReadAuthorizationMatrix(t *testing.T, ctx context.Context, db *sql.DB, pool *pgxpool.Pool, h *httpapi.SP04Handlers, b source.BoundSourceContext) {
	t.Helper()
	scope, _ := json.Marshal(map[string]any{"clusterUids": []string{b.ClusterUID}, "namespaces": []string{"eval-query-r1"}})
	account := newNativeHoldAccount(t, ctx, db, pool, b.TenantID, "operator", string(scope))
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: account.subject, Roles: []auth.Role{auth.Operator}, ClusterScopes: []uuid.UUID{b.ClusterID}, RequestID: uuid.NewString()}
	requestCtx := auth.WithRequestContext(account.ctx, actor)
	receipts := []map[string]any{}
	read := func(label string, c context.Context, namespace string, allowed bool) {
		reply := httptest.NewRecorder()
		h.ServeHTTP(reply, httptest.NewRequest("GET", "/api/v1/resources?clusterUid="+url.QueryEscape(b.ClusterUID)+"&namespace="+namespace, nil).WithContext(c))
		if allowed {
			var page struct {
				Data []resource.Entity `json:"data"`
			}
			if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &page) != nil || len(page.Data) != 1 || page.Data[0].Namespace != "eval-query-r1" {
				t.Fatalf("%s: expected exactly the permitted resource, status=%d body=%s", label, reply.Code, reply.Body.String())
			}
		} else if reply.Code < 400 || strings.Contains(reply.Body.String(), "zh-001-eval-query-r1") {
			t.Fatalf("%s: refusal leaked or returned success, status=%d body=%s", label, reply.Code, reply.Body.String())
		}
		receipts = append(receipts, map[string]any{"case": label, "status": reply.Code, "passed": true})
	}
	read("namespace_allowed", requestCtx, "eval-query-r1", true)
	read("namespace_outside_grant", requestCtx, "eval-resource-r1", false)
	foreign := actor
	foreign.TenantID = uuid.New()
	read("foreign_tenant", auth.WithRequestContext(account.ctx, foreign), "eval-query-r1", false)
	foreign = actor
	foreign.Subject = "user:" + uuid.NewString()
	read("foreign_subject", auth.WithRequestContext(account.ctx, foreign), "eval-query-r1", false)
	read("native_session_missing", auth.WithRequestContext(ctx, actor), "eval-query-r1", false)
	if _, err := db.ExecContext(ctx, `UPDATE identity.role_grants SET status='revoked',revoked_at=clock_timestamp(),revoked_reason='read closure regression',authorization_version=authorization_version+1 WHERE tenant_id=$1 AND user_id=$2`, b.TenantID, account.userID); err != nil {
		t.Fatal(err)
	}
	read("grant_revoked", requestCtx, "eval-query-r1", false)
	// Withdrawal is intentionally last: revisions only move forward in this
	// disposable database and no frozen job is granted a replacement source.
	fresh := newNativeHoldAccount(t, ctx, db, pool, b.TenantID, "operator", string(scope))
	actor.Subject = fresh.subject
	if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled',revision=revision+1 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	read("source_withdrawn", auth.WithRequestContext(fresh.ctx, actor), "eval-query-r1", false)
	raw, _ := json.MarshalIndent(map[string]any{"schemaVersion": "investigation-read-authorization/v1", "cases": receipts}, "", "  ")
	output := os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT")
	if output != "" {
		if err := os.WriteFile(filepath.Join(filepath.Dir(output), "authorization-matrix.json"), append(raw, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("native read authorization matrix passed", len(receipts))
}

// This second source is the actual local API server. Only a labelled, owned
// namespace and a Service are created; existing workloads are never changed.
func assistantReadLiveKubernetes(t *testing.T, ctx context.Context, db *sql.DB, b source.BoundSourceContext) app.SP04Cluster {
	t.Helper()
	sid, cid := uuid.New(), uuid.New()
	collector, ns := sp04OwnedKubernetes(t, ctx, b.TenantID.String(), sid.String())
	collector.Namespaces = []string{ns}
	var object struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
	}
	payload, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": map[string]any{"name": "read-service", "namespace": ns}, "spec": map[string]any{"ports": []any{map[string]any{"port": 8080, "targetPort": 8080}}, "type": "ClusterIP"}})
	raw := sp04Kubectl(t, ctx, payload, "create", "-f", "-", "-o", "json")
	if json.Unmarshal(raw, &object) != nil || object.Metadata.UID == "" {
		t.Fatal("actual Service identity unavailable")
	}
	mapping, _ := json.Marshal(datascope.Mapping{Scopes: map[string][]string{"cluster": {collector.ClusterUID}, "namespace": {ns}}})
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.cluster_registrations(tenant_id,cluster_id,cluster_uid,display_name) VALUES($1,$2,$3,'owned actual API source')`, b.TenantID, cid, collector.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_registrations(tenant_id,source_id,cluster_id,source_type,instance_key,auth_ref,backend_logical_id,data_scope_mapping) VALUES($1,$2,$3,'kubernetes','owned-actual-api','openbao://test/collector',$4,$5)`, b.TenantID, sid, cid, collector.BackendLogicalID, mapping); err != nil {
		t.Fatal(err)
	}
	id := resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: collector.ClusterUID, APIGroup: "core", Kind: "Service", StableID: object.Metadata.UID}.String()
	manifest, _ := json.Marshal(map[string]any{"clusterUid": collector.ClusterUID, "clusterId": cid, "canonicalId": id, "namespace": ns, "sourceId": sid, "actualKubernetesAPI": true})
	output := os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT")
	if err := os.WriteFile(filepath.Join(filepath.Dir(output), "actual-source.json"), append(manifest, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	return collector
}

func assistantReadLiveModel(t *testing.T, ctx context.Context, db *sql.DB, h *httpapi.SP04Handlers, b source.BoundSourceContext, repo assistant.Repository) {
	t.Helper()
	if os.Getenv("OPS_ASSISTANT_READ_ORBSTACK") != "1" {
		return
	}
	output := filepath.Dir(os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT"))
	var actual struct {
		ClusterUID  string    `json:"clusterUid"`
		ClusterID   uuid.UUID `json:"clusterId"`
		CanonicalID string    `json:"canonicalId"`
		Namespace   string    `json:"namespace"`
	}
	raw, err := os.ReadFile(filepath.Join(output, "actual-source.json"))
	if err != nil || json.Unmarshal(raw, &actual) != nil {
		t.Fatal("actual source manifest unavailable")
	}
	scopeRaw, _ := json.Marshal(map[string]any{"clusterUids": []string{actual.ClusterUID}, "namespaces": []string{actual.Namespace}})
	account := newNativeHoldAccount(t, ctx, db, h.Pool.(*pgxpool.Pool), b.TenantID, "operator", string(scopeRaw))
	requestCtx := auth.WithRequestContext(account.ctx, auth.RequestContext{TenantID: b.TenantID, Subject: account.subject, Roles: []auth.Role{auth.Operator}, ClusterScopes: []uuid.UUID{actual.ClusterID}, RequestID: uuid.NewString()})
	// Wait for the actual informer projection, without inventing a graph revision.
	var resolved graph.Result
	for n := 0; n < 200; n++ {
		reply := httptest.NewRecorder()
		h.ServeHTTP(reply, httptest.NewRequest("GET", "/api/v1/resources/by-canonical-id?clusterUid="+actual.ClusterUID+"&canonicalId="+url.QueryEscape(actual.CanonicalID), nil).WithContext(requestCtx))
		var page struct {
			Data graph.Result `json:"data"`
		}
		json.Unmarshal(reply.Body.Bytes(), &page)
		if reply.Code == 200 && len(page.Data.Nodes) == 1 && page.Data.Nodes[0].CanonicalID == actual.CanonicalID && page.Data.Freshness == "fresh" {
			resolved = page.Data
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(resolved.Nodes) != 1 {
		t.Fatal("actual Kubernetes source did not become readable")
	}
	grant, err := (graph.Authorization{Pool: h.Pool}).Effective(requestCtx, b.TenantID.String(), account.subject, actual.ClusterUID)
	if err != nil {
		t.Fatal(err)
	}
	scope := analytics.CloneScope(grant)
	scope.Resources = []string{actual.CanonicalID}
	scope.Namespaces = []string{actual.Namespace}
	scope.ClusterScoped = false
	now := time.Now().UTC()
	rc := assistant.ResourceContext{SchemaVersion: "resource-investigation-context/v1", ContextID: uuid.New(), TenantID: b.TenantID.String(), OwnerSubject: account.subject, ClusterUID: actual.ClusterUID, Resources: []assistant.Candidate{{CanonicalID: actual.CanonicalID, Kind: "Service", Name: "read-service", Namespace: actual.Namespace, ObservedAt: resolved.Nodes[0].UpdatedAt}}, Symptom: "核查当前 Service 的只读证据", TimeRange: assistant.TimeRange{From: now.Add(-5 * time.Minute), To: now, Timezone: "Asia/Shanghai"}, ResolvedAt: now, ObservationRevision: resolved.GraphRevision, GrantSnapshotDigest: graph.ScopeDigest(grant), ExecutionScope: scope, ExecutionScopeDigest: graph.ScopeDigest(scope)}
	rc.ContextDigest = graph.ScopeDigest(rc)
	conversation, err := repo.Create(requestCtx, assistant.Conversation{TenantID: b.TenantID, OwnerSubject: account.subject, Title: "actual Kubernetes read-only evidence", Mode: "troubleshoot", AuthorizationDomain: "operational", ClusterUID: actual.ClusterUID, Binding: assistant.ConversationBinding{Timezone: "Asia/Shanghai", Selection: analytics.Selection{Namespaces: []string{actual.Namespace}}, ResourceContext: &rc}})
	if err != nil {
		t.Fatal(err)
	}
	revision := conversation.Revision
	var parent *uuid.UUID
	receipts := []map[string]any{}
	for index, message := range []string{"请调用 get_resource_context 读取绑定 Service 当前快照，说明 namespace、name 和 canonicalId。未知属性明确标为未知，不要推断故障原因。", "继续针对刚才同一对象，复核当前证据与来源是否仍可用，不切换对象或扩大范围。"} {
		turn, err := repo.Submit(requestCtx, b.TenantID, conversation.ConversationID, account.subject, fmt.Sprintf("actual-read-%d", index), assistant.SubmitMessage{Message: message, ExpectedConversationRevision: revision, ParentTurnID: parent})
		if err != nil {
			t.Fatal(err)
		}
		revision = turn.ConversationRevision
		deadline := time.Now().Add(150 * time.Second)
		for time.Now().Before(deadline) {
			turn, err = repo.Turn(requestCtx, b.TenantID, turn.TurnID, account.subject)
			if err != nil || (turn.State != "queued" && turn.State != "running") {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		var answer struct {
			EntityRefs []string `json:"entityRefs"`
		}
		if err != nil || turn.State != "completed" || json.Unmarshal(turn.Answer, &answer) != nil {
			t.Fatalf("actual model read failed state=%s code=%s err=%v", turn.State, turn.ErrorCode, err)
		}
		contains := false
		for _, id := range answer.EntityRefs {
			if id == actual.CanonicalID {
				contains = true
			}
		}
		if !contains {
			t.Fatal("actual model answer did not reference the permitted Service")
		}
		var reads int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM investigation.steps WHERE tenant_id=$1 AND job_id=$2 AND tool_name='get_resource_context' AND state='succeeded'`, b.TenantID, turn.JobID).Scan(&reads); err != nil || reads == 0 {
			t.Fatal("actual model did not obtain signed resource evidence", err)
		}
		receipts = append(receipts, map[string]any{"turnId": turn.TurnID, "jobId": turn.JobID, "state": turn.State, "signedResourceReads": reads, "answer": json.RawMessage(turn.Answer)})
		parent = &turn.TurnID
	}
	proof, _ := json.MarshalIndent(map[string]any{"schemaVersion": "actual-investigation-read/v1", "actualKubernetesAPI": true, "nativeAuthorization": true, "canonicalId": actual.CanonicalID, "namespace": actual.Namespace, "graphRevision": resolved.GraphRevision, "turns": receipts}, "", "  ")
	if err := os.WriteFile(filepath.Join(output, "actual-model-read.json"), append(proof, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	t.Log("actual Kubernetes native model read and follow-up passed")
}
