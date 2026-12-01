package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/app"
	"ops-platform/internal/auth"
	"ops-platform/internal/datascope"
	"ops-platform/internal/evidence"
	"ops-platform/internal/observability"
	"ops-platform/internal/source"
)

// Real registry/audit/observation SQL and the real worker reconcile loop; the
// Victoria endpoint is never queried (no scope probe), so no protocol fixture
// is implied. The credential file is the only material under test.
func TestSP04SourceCredentialBindingLifecycle(t *testing.T) {
	base, db, pool, b := sp05DatabaseTimed(t, 2*time.Minute)
	defer pool.Close()
	ctx, cancel := context.WithTimeout(base, 100*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,'binding-admin','platform_admin')`, b.TenantID, uuid.New()); err != nil {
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
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "binding-admin", Roles: []auth.Role{auth.PlatformAdmin}}
	originalRef := "openbao://sp05/binding-vm"
	rotatedRef := "openbao://sp05/binding-vm-rotated"
	registered, err := registerSourceInTenant(ctx, apiPool, registry, actor, source.RegisterCommand{
		SourceType: "victoriametrics", InstanceKey: "binding-vm", AuthRef: originalRef, BackendLogicalID: "binding-vm", AllowedSchemas: []string{"finding-envelope/v1"},
		DataScopeMapping: source.DataScopeMapping{NativeTenant: "account-binding", Scopes: map[string][]string{"namespace": {"apps"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	credential := func(path, authRef string, revision int64) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"schemaVersion": "ops-source-http-credentials/v2", "mode": "basic", "username": "binding-user", "password": "binding-fixture-password-0123456789", "authRef": authRef, "credentialRevision": revision})
		if err := os.WriteFile(path+".next", raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".next", path); err != nil {
			t.Fatal(err)
		}
	}
	directory := t.TempDir()
	credFile := filepath.Join(directory, "binding-vm-credential")
	credential(credFile, originalRef, 1)
	config, _ := sp04RuntimeTLS(t, "credential-binding")
	scope := datascope.Mapping{NativeTenant: "account-binding", Scopes: map[string][]string{"namespace": {"apps"}}}
	sourceConfig := func(authRef string, credentialRevision, revision int64) app.SP04Source {
		return app.SP04Source{Name: "victoriametrics", AuthRef: authRef, CredentialRevision: credentialRevision, CredentialFile: credFile,
			Binding: evidence.Binding{Tenant: b.TenantID.String(), SourceID: registered.SourceID.String(), Revision: revision, SourceType: "victoriametrics", BackendLogicalID: "binding-vm", Endpoint: "https://127.0.0.1:9", ScopeMapping: scope}}
	}
	config.Sources = []app.SP04Source{sourceConfig(originalRef, 1, 1)}
	runtimeFile := sp04ConfigFile(t, config)
	t.Setenv("SP04_RUNTIME_FILE", runtimeFile)
	runtime, err := observability.NewRuntime(ctx, "source-credential-binding")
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
				t.Fatalf("credential binding lifecycle timeout: degraded=%v", runtime.Metrics.BusinessDegraded())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	observation := func() (string, string, int64) {
		rows, err := registry.ListSources(ctx, actor)
		if err != nil {
			return "", "", 0
		}
		for _, row := range rows {
			if row.SourceID == registered.SourceID {
				if row.Credential == nil {
					return "nil", "", 0
				}
				return row.Credential.State, row.Credential.Reason, row.Credential.CredentialRevision
			}
		}
		return "missing", "", 0
	}
	await(func() bool {
		state, reason, revision := observation()
		return state == "effective" && reason == "credential_binding_matched" && revision == 1
	})
	_, err = rotateSourceInTenant(ctx, apiPool, registry, actor, registered.SourceID, source.CredentialRotationCommand{ExpectedRevision: 1, AuthRef: rotatedRef})
	if err != nil {
		t.Fatal(err)
	}
	await(func() bool { return runtime.Metrics.BusinessDegraded() })
	await(func() bool {
		state, reason, revision := observation()
		return state == "pending" && reason == "rotation_recorded_runtime_pending" && revision == 1
	})
	// The declared values now match the rotated registration, but the material
	// file still declares revision 1: a recorded save must not restart
	// collection on provably stale credentials.
	config.Sources = []app.SP04Source{sourceConfig(rotatedRef, 2, 2)}
	if raw, err := json.Marshal(config); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(runtimeFile+".next", raw, 0600); err != nil {
		t.Fatal(err)
	} else if err := os.Rename(runtimeFile+".next", runtimeFile); err != nil {
		t.Fatal(err)
	}
	time.Sleep(7 * time.Second)
	if !runtime.Metrics.BusinessDegraded() {
		t.Fatal("stale credential material was accepted as rotated")
	}
	if state, _, _ := observation(); state != "pending" {
		t.Fatalf("stale material changed the credential state: %s", state)
	}
	credential(credFile, rotatedRef, 2)
	await(func() bool { return !runtime.Metrics.BusinessDegraded() })
	await(func() bool {
		state, reason, revision := observation()
		return state == "effective" && reason == "credential_binding_matched" && revision == 2
	})
	rows, err := registry.ListSources(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.SourceID == registered.SourceID && (row.Credential == nil || row.Credential.MaterialDigest == "") {
			t.Fatal("effective credential observation omitted its material digest prefix")
		}
	}
	stop()
	t.Log("real worker/SQL: v2 envelope bound file to registration; rotation degraded the worker; values-only update stayed stopped on stale material; material update recovered with revision 2 effective")
}
