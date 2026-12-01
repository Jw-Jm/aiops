package integration

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/app"
	"ops-platform/internal/auth"
	"ops-platform/internal/evidence"
	"ops-platform/internal/observability"
	"ops-platform/internal/source"
)

// Kubernetes TLS/auth/list/watch/Lease are explicitly a protocol fixture. The
// Worker, registry revisions/audit, reconciliation and coverage SQL are real.
func TestSP04RegistrationRebindLifecycle(t *testing.T) {
	base, db, pool, b := sp05DatabaseTimed(t, 2*time.Minute)
	defer pool.Close()
	ctx, cancel := context.WithTimeout(base, 100*time.Second)
	defer cancel()
	var active atomic.Int64
	var readsMu sync.Mutex
	reads := []string{}
	jwt := func(label string) string {
		body, _ := json.Marshal(map[string]any{"sub": label, "exp": time.Now().Add(time.Hour).Unix()})
		return "header." + base64.RawURLEncoding.EncodeToString(body) + ".fixture-signature"
	}
	tokenA, tokenB := jwt("fixture-a"), jwt("fixture-b")
	var accepted atomic.Value
	accepted.Store(tokenA)
	var mu sync.Mutex
	lease := map[string]any{"apiVersion": "coordination.k8s.io/v1", "kind": "Lease", "metadata": map[string]any{"name": "graph", "namespace": "apps", "uid": uuid.NewString(), "resourceVersion": "1", "annotations": map[string]any{"ops.platform/owner-epoch": "0"}}, "spec": map[string]any{}}
	sequence := 1
	kube := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+accepted.Load().(string) {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if sp04PermissionProtocolReply(w, r, "apps", "graph") {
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
				m := next["metadata"].(map[string]any)
				old := lease["metadata"].(map[string]any)
				if m["uid"] != old["uid"] || m["resourceVersion"] != old["resourceVersion"] {
					w.WriteHeader(409)
					return
				}
				sequence++
				m["resourceVersion"] = strconv.Itoa(sequence)
				lease = next
			}
			json.NewEncoder(w).Encode(lease)
			return
		}
		if r.Method != "GET" {
			w.WriteHeader(405)
			return
		}
		readsMu.Lock()
		reads = append(reads, r.URL.Path)
		readsMu.Unlock()
		if r.URL.Query().Get("watch") == "true" {
			active.Add(1)
			defer active.Add(-1)
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				if err := json.NewEncoder(w).Encode(map[string]any{"type": "BOOKMARK", "object": map[string]any{"apiVersion": "v1", "kind": "PartialObjectMetadata", "metadata": map[string]any{"resourceVersion": "1", "annotations": map[string]string{"k8s.io/initial-events-end": "true"}}}}); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-tick.C:
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"apiVersion": "v1", "kind": "List", "metadata": map[string]string{"resourceVersion": "1"}, "items": []any{}})
	}))
	defer kube.Close()
	directory := t.TempDir()
	ca, token := filepath.Join(directory, "kube-ca.pem"), filepath.Join(directory, "collector.token")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: kube.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte(tokenA), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET data_scope_mapping=jsonb_build_object('scopes',jsonb_build_object('cluster',jsonb_build_array($3::text),'namespace','["apps","secondary"]'::jsonb)) WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID, b.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.source_registration_revisions(tenant_id,source_id,revision,auth_ref,credential_revision,status,scope,actor_subject) SELECT tenant_id,source_id,revision,auth_ref,credential_revision,status,jsonb_build_object('source_type',source_type,'backend_logical_id',backend_logical_id,'cluster_uid',$3::text,'data_scope_mapping',data_scope_mapping),'fixture-baseline' FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID, b.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,'rebind-admin','platform_admin')`, b.TenantID, uuid.New()); err != nil {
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
	apiPool, err := pgxpool.NewWithConfig(ctx, runtimePoolConfig(t, ctx, db, dsn, "api_runtime_role"))
	if err != nil {
		t.Fatal(err)
	}
	defer apiPool.Close()
	registry, err := source.NewService(apiPool, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "rebind-admin", Roles: []auth.Role{auth.PlatformAdmin}}
	config, _ := sp04RuntimeTLS(t, "owned-rebind")
	config.Clusters = []app.SP04Cluster{{Tenant: b.TenantID.String(), SourceID: b.SourceID.String(), SourceRevision: 1, BackendLogicalID: "sp05-native", ClusterUID: b.ClusterUID, Endpoint: kube.URL, CAFile: ca, TokenFile: token, LeaseNamespace: "apps", LeaseName: "graph", Namespaces: []string{"apps", "secondary"}}}
	path := sp04ConfigFile(t, config)
	t.Setenv("SP04_RUNTIME_FILE", path)
	runtime, err := observability.NewRuntime(ctx, "owned-registration-rebind")
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close(context.Background())
	stop, err := app.StartSP04Worker(ctx, pool, &evidence.ArchiveService{Pool: pool}, runtime)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	await := func(check func() bool) {
		t.Helper()
		for {
			if check() {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("rebind lifecycle timeout: active watches=%d", active.Load())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	proof := func(revision int64) bool {
		var kinds int
		err := db.QueryRowContext(ctx, `SELECT count(DISTINCT gvr) FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND source_revision=$3 AND watch_connected AND watch_continuous AND NOT has_error AND checkpoint_kind<>'stop'`, b.TenantID, b.SourceID, revision).Scan(&kinds)
		if err != nil || kinds != 17 {
			return false
		}
		rows, err := registry.ListSources(ctx, actor)
		return err == nil && len(rows) == 1 && rows[0].Permission != nil && rows[0].Permission.State == "passed" && rows[0].Permission.SourceRevision == revision
	}
	await(func() bool { return proof(1) })
	update := func(revision int64, status string, mapping *source.DataScopeMapping) {
		t.Helper()
		_, err := updateSourceInTenant(ctx, apiPool, registry, actor, b.SourceID, source.SourceUpdateCommand{ExpectedRevision: revision, Status: status, DataScopeMapping: mapping})
		if err != nil {
			t.Fatal(err)
		}
	}
	update(1, "disabled", nil)
	await(func() bool { return active.Load() == 0 })
	update(2, "active", nil)
	await(func() bool { return proof(3) })
	narrow := source.DataScopeMapping{Scopes: map[string][]string{"cluster": {b.ClusterUID}, "namespace": {"apps"}}}
	update(3, "", &narrow)
	await(func() bool { return proof(4) && active.Load() == 17 })
	readsMu.Lock()
	boundary := len(reads)
	readsMu.Unlock()
	time.Sleep(1200 * time.Millisecond)
	readsMu.Lock()
	for _, path := range reads[boundary:] {
		if strings.Contains(path, "/namespaces/secondary/") {
			t.Errorf("collection exceeded narrowed scope: %s", path)
		}
	}
	readsMu.Unlock()
	_, err = rotateSourceInTenant(ctx, apiPool, registry, actor, b.SourceID, source.CredentialRotationCommand{ExpectedRevision: 4, AuthRef: "openbao://sp05/rotated"})
	if err != nil {
		t.Fatal(err)
	}
	await(func() bool { return active.Load() == 0 && runtime.Metrics.BusinessDegraded() })
	if proof(5) {
		t.Fatal("rotated registration inherited collection proof")
	}
	accepted.Store(tokenB)
	if err := os.WriteFile(token+".next", []byte(tokenB), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(token+".next", token); err != nil {
		t.Fatal(err)
	}
	config.Clusters[0].SourceRevision = 5
	config.Clusters[0].Namespaces = []string{"apps"}
	raw, _ := json.Marshal(config)
	if err := os.WriteFile(path+".next", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".next", path); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return proof(5) && !runtime.Metrics.BusinessDegraded() })
	stop()
	await(func() bool { return active.Load() == 0 })
	t.Log("17-GVR real worker/SQL: disable stopped watches; unchanged credential reenabled revision 3; narrowing rebound revision 4 without secondary namespace reads; rotation remained pending until revision 5 runtime credential provisioning; recovered without reinstall")
}
