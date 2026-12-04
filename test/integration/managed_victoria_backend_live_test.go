package integration

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/app"
	"ops-platform/internal/auth"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
	"ops-platform/internal/source"
)

type victoriaLiveAuth struct {
	base               http.RoundTripper
	username, password string
}

func (a victoriaLiveAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.SetBasicAuth(a.username, a.password)
	return a.base.RoundTrip(r)
}

// Actual isolated Victoria backends plus actual projected OpenBao identities.
// Canary observations are deliberately injected, not production telemetry.
func TestManagedVictoriaBackendAdmissionLive(t *testing.T) {
	if os.Getenv("OPS_MANAGED_VICTORIA_LIVE") != "1" {
		t.Skip("owned TLS Victoria/OpenBao harness required")
	}
	rawCA, err := os.ReadFile(os.Getenv("OPS_MANAGED_VICTORIA_CA"))
	if err != nil {
		t.Fatal(err)
	}
	cluster, ns, uid := os.Getenv("OPS_MANAGED_VICTORIA_CLUSTER"), os.Getenv("OPS_MANAGED_VICTORIA_NAMESPACE"), os.Getenv("OPS_MANAGED_VICTORIA_UID")
	if cluster == "" || ns == "" || uid == "" {
		t.Fatal("actual observed Kubernetes identity required")
	}
	for _, kind := range []string{"victoriametrics", "victorialogs"} {
		t.Run(kind, func(t *testing.T) {
			ctx, db, worker, b := sp05Database(t, sp05Seed{Tenant: uuid.New(), Source: uuid.New(), ClusterUID: cluster, Namespace: ns, Backend: "owned-kubernetes"})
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
			actor := auth.RequestContext{TenantID: b.TenantID, Subject: "owned-victoria-admin", Roles: []auth.Role{auth.PlatformAdmin}}
			if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,$3,'platform_admin')`, b.TenantID, uuid.New(), actor.Subject); err != nil {
				t.Fatal(err)
			}
			registry, _ := source.NewService(api, nil)
			reg, err := registerSourceInTenant(ctx, api, registry, actor, source.RegisterCommand{SourceType: kind, InstanceKey: "actual-" + kind, ClusterID: &b.ClusterID, AuthRef: "openbao://owned/" + kind, AllowedSchemas: []string{"finding-envelope/v2"}, BackendLogicalID: "actual-" + kind, DataScopeMapping: source.DataScopeMapping{RequiredLabels: map[string]string{"tenant": b.TenantID.String()}, Scopes: map[string][]string{"cluster": {cluster}, "namespace": {ns}}}})
			if err != nil {
				t.Fatal(err)
			}
			endpoint := os.Getenv("OPS_MANAGED_VICTORIA_METRICS_URL")
			if kind == "victorialogs" {
				endpoint = os.Getenv("OPS_MANAGED_VICTORIA_LOGS_URL")
			}
			u, err := url.Parse(endpoint)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("SOURCE_ALLOWED_CIDRS", "127.0.0.1/32")
			t.Setenv("SOURCE_ALLOWED_PORTS", u.Port())
			t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_API_TOKEN_FILE"))
			service, err := app.NewSourceConnectionService(api, "ops-api")
			if err != nil {
				t.Fatal(err)
			}
			input := source.ConnectionInput{ExpectedRevision: 1, Endpoint: endpoint, Mode: "basic", Username: "reader", Password: os.Getenv("OPS_MANAGED_VICTORIA_PASSWORD"), CAPEM: string(rawCA)}
			err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
				var e error
				reg, e = service.Save(ctx, tx, actor, reg.SourceID, input)
				return e
			})
			if err != nil {
				t.Fatal("actual backend connection", err)
			}
			// Worker opens the exact material through its own projected identity.
			t.Setenv("OPENBAO_PROJECTED_TOKEN_FILE", os.Getenv("OPS_SOURCE_WORKER_TOKEN_FILE"))
			reader, err := app.NewSourceConnectionService(worker, "ops-worker")
			if err != nil {
				t.Fatal(err)
			}
			var material source.ConnectionMaterial
			err = persistence.WithTenantTx(ctx, worker, b.TenantID, func(tx pgx.Tx) error { var e error; material, e = reader.ReadCurrent(ctx, tx, reg); return e })
			if err != nil || material.Input.Password != input.Password {
				t.Fatal("sealed material worker read failed", err)
			}
			client, err := reader.Client(material.Input)
			if err != nil {
				t.Fatal(err)
			}
			client.Transport = victoriaLiveAuth{client.Transport, input.Username, input.Password}
			defer client.CloseIdleConnections()
			binding := evidence.Binding{Tenant: b.TenantID.String(), SourceID: reg.SourceID.String(), Revision: reg.Revision, SourceType: kind, BackendLogicalID: reg.BackendLogicalID, Endpoint: endpoint, ScopeMapping: reg.DataScopeMapping}
			repo := evidence.Repository{Pool: worker}
			adapter, err := evidence.NewVictoria(kind, binding, client, repo.Authorize)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			q := evidence.Query{ResourceCanonicalID: (resource.CanonicalID{Domain: "k8s", Tenant: binding.Tenant, Scope: cluster, APIGroup: "core", Kind: "Pod", StableID: uid}).String(), Namespace: ns, Template: "pod-phase/v1", From: now.Add(-time.Minute), To: now, Limit: 1, Scope: graph.Scope{Tenant: binding.Tenant, Cluster: cluster, Namespaces: []string{ns}}}
			if kind == "victorialogs" {
				q.Template = "resource-logs/v1"
			}
			if err := repo.VerifyVictoria(ctx, adapter, q); !errors.Is(err, evidence.ErrScopeUnverified) {
				t.Fatal("empty actual backend admitted", err)
			}
			path, content, body := "/api/v1/import/prometheus", "text/plain", fmt.Sprintf("kube_pod_status_phase{tenant=%q,cluster=%q,namespace=%q,uid=%q,phase=\"Running\"} 1 %d\n", binding.Tenant, cluster, ns, uid, now.Add(-45*time.Second).UnixMilli())
			if kind == "victorialogs" {
				path = "/insert/jsonline?_stream_fields=tenant,cluster,namespace,uid"
				content = "application/stream+json"
				raw, _ := json.Marshal(map[string]string{"_time": now.Add(-15 * time.Second).Format(time.RFC3339Nano), "_msg": "owned read-only admission canary", "tenant": binding.Tenant, "cluster": cluster, "namespace": ns, "uid": uid})
				body = string(raw) + "\n"
			}
			req, _ := http.NewRequestWithContext(ctx, "POST", endpoint+path, strings.NewReader(body))
			req.Header.Set("Content-Type", content)
			response, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != 200 && response.StatusCode != 204 {
				t.Fatal("canary insertion", response.StatusCode)
			}
			deadline := time.Now().Add(20 * time.Second)
			for {
				err = repo.VerifyVictoria(ctx, adapter, q)
				if err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("actual scoped canary not admitted", err)
				}
				time.Sleep(300 * time.Millisecond)
			}
			items, err := registry.ListSources(ctx, actor)
			if err != nil {
				t.Fatal(err)
			}
			verified := false
			for _, item := range items {
				if item.SourceID == reg.SourceID {
					verified = item.QueryCapability["verification"] == "verified"
				}
			}
			if !verified {
				t.Fatal("SQL/public projection did not record current backend proof")
			}
			wrong := input
			wrong.ExpectedRevision = reg.Revision
			wrong.Password = "deliberately-stale-owned-credential"
			err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error { _, e := service.Save(ctx, tx, actor, reg.SourceID, wrong); return e })
			if !errors.Is(err, source.ErrConnectionRejected) {
				t.Fatal("actual backend accepted stale material", err)
			}
			if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled',revision=revision+1 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, reg.SourceID); err != nil {
				t.Fatal(err)
			}
			if err := repo.CheckBinding(ctx, binding); err == nil {
				t.Fatal("disabled source retained query authority")
			}
			err = persistence.WithTenantTx(ctx, worker, b.TenantID, func(tx pgx.Tx) error { _, e := reader.ReadCurrent(ctx, tx, reg); return e })
			if err == nil {
				t.Fatal("disabled source retained material authority")
			}
			t.Log("actual TLS+Basic backend; API Transit save; Worker projected decrypt; empty denied; scoped canary and negative expansions passed; SQL verification; stale credentials and disabled binding denied")
		})
	}
}
