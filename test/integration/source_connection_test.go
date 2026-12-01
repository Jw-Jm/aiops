package integration

import (
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"ops-platform/internal/evidence"
	"ops-platform/internal/graph"
	"ops-platform/internal/resource"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/egress"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/persistence"
	"ops-platform/internal/source"
)

// In-memory protector only: these tests prove SQL/scope/probe atomicity, not
// live Transit encryption. Actual projected-identity acceptance is separate.
func TestSourceConnectionAtomicSealingAndScope(t *testing.T) {
	ctx, db, worker, b := sp05Database(t)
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
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "source-admin", Roles: []auth.Role{auth.PlatformAdmin}}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,$3,'platform_admin')`, b.TenantID, uuid.New(), actor.Subject); err != nil {
		t.Fatal(err)
	}
	registrationService, _ := source.NewService(api, nil)
	registered, err := registerSourceInTenant(ctx, api, registrationService, actor, source.RegisterCommand{SourceType: "victoriametrics", InstanceKey: "managed-vm", ClusterID: &b.ClusterID, AuthRef: "openbao://sources/managed-vm", AllowedSchemas: []string{"finding-envelope/v2"}, BackendLogicalID: "managed-vm", DataScopeMapping: source.DataScopeMapping{RequiredLabels: map[string]string{"tenant": b.TenantID.String()}, Scopes: map[string][]string{"cluster": {b.ClusterUID}, "namespace": {"apps"}}}})
	if err != nil {
		t.Fatal(err)
	}
	var probes atomic.Int32
	var metricData atomic.Bool
	metricUID := uuid.NewString()
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		if r.URL.Path == "/api/v1/query_range" {
			rows := []any{}
			if metricData.Load() {
				rows = append(rows, map[string]any{"metric": map[string]string{"tenant": b.TenantID.String(), "cluster": b.ClusterUID, "namespace": "apps", "uid": metricUID}, "values": []any{[]any{time.Now().Unix(), "1"}}})
			}
			json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": rows}})
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "reader" || password != "external-fixture-password" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"success","data":{"result":[]}}`))
	}))
	defer backend.Close()
	allowed, _ := egress.AllowedCIDRs("127.0.0.1/32")
	service := source.ConnectionService{Pool: api, Sealer: modelconnection.SealerFromProtector(&fixtureModelProtector{}), Allowed: allowed}
	input := source.ConnectionInput{ExpectedRevision: 1, Endpoint: backend.URL, Mode: "basic", Username: "reader", Password: "external-fixture-password", CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw}))}
	save := func(a auth.RequestContext, in source.ConnectionInput) (source.SourceRegistration, error) {
		var result source.SourceRegistration
		err := persistence.WithTenantTx(ctx, api, a.TenantID, func(tx pgx.Tx) error {
			var err error
			result, err = service.Save(ctx, tx, a, registered.SourceID, in)
			return err
		})
		return result, err
	}
	current, err := save(actor, input)
	if err != nil || current.Revision != 2 || current.CredentialRevision != 2 || current.Connection == nil {
		t.Fatalf("save revision=%d cred=%d err=%v", current.Revision, current.CredentialRevision, err)
	}
	public, _ := json.Marshal(current)
	if strings.Contains(string(public), input.Password) {
		t.Fatal("secret exposed through source view")
	}
	if _, err = save(actor, input); !errors.Is(err, source.ErrRevisionConflict) {
		t.Fatal("stale revision accepted", err)
	}
	if probes.Load() != 1 {
		t.Fatal("stale write performed another upstream read")
	}
	input.ExpectedRevision = 2
	input.Password = "wrong-credential"
	if _, err = save(actor, input); !errors.Is(err, source.ErrConnectionRejected) {
		t.Fatal("bad credential accepted", err)
	}
	input.Password = "external-fixture-password"
	denied := actor
	denied.Subject = "operator-only"
	denied.Roles = []auth.Role{auth.Operator}
	if _, err = save(denied, input); err == nil {
		t.Fatal("operator gained material-write access")
	}
	var opened source.ConnectionMaterial
	err = persistence.WithTenantTx(ctx, worker, b.TenantID, func(tx pgx.Tx) error { var err error; opened, err = service.ReadCurrent(ctx, tx, current); return err })
	if err != nil || opened.Input.Password != input.Password || len(opened.BindingNonce) != 43 {
		t.Fatal("worker material binding failed", err)
	}
	// Explicit matrix protocol fixture tests the existing isolation verifier
	// plus actual SQL/API projection; this is not a live Victoria backend.
	binding := evidence.Binding{Tenant: b.TenantID.String(), SourceID: current.SourceID.String(), Revision: current.Revision, SourceType: "victoriametrics", BackendLogicalID: current.BackendLogicalID, Endpoint: backend.URL, ScopeMapping: current.DataScopeMapping}
	repo := evidence.Repository{Pool: worker}
	adapter, err := evidence.NewVictoria("victoriametrics", binding, backend.Client(), repo.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	query := evidence.Query{ResourceCanonicalID: (resource.CanonicalID{Domain: "k8s", Tenant: binding.Tenant, Scope: b.ClusterUID, APIGroup: "core", Kind: "Pod", StableID: metricUID}).String(), Namespace: "apps", Template: "pod-phase/v1", From: now.Add(-time.Minute), To: now, Limit: 1, Scope: graph.Scope{Tenant: binding.Tenant, Cluster: b.ClusterUID, Namespaces: []string{"apps"}}}
	if err := repo.VerifyVictoria(ctx, adapter, query); err == nil {
		t.Fatal("empty backend enabled query admission")
	}
	metricData.Store(true)
	if err := repo.VerifyVictoria(ctx, adapter, query); err != nil {
		t.Fatal("bounded positive matrix proof", err)
	}
	items, err := registrationService.ListSources(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	verified := false
	for _, item := range items {
		if item.SourceID == current.SourceID {
			verified = item.QueryCapability["verification"] == "verified"
		}
	}
	if !verified {
		t.Fatal("exact current managed proof not projected")
	}
	err = persistence.WithTenantTx(ctx, worker, uuid.New(), func(tx pgx.Tx) error {
		var ignored string
		return tx.QueryRow(ctx, `SELECT endpoint FROM platform.source_connection_materials WHERE source_id=$1`, registered.SourceID).Scan(&ignored)
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("cross-tenant material read allowed", err)
	}
	err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE platform.source_connection_materials SET mode='bearer' WHERE source_id=$1`, registered.SourceID)
		return err
	})
	if err == nil {
		t.Fatal("material revision mutable by API role")
	}
	var rows, audits int
	if err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM platform.source_connection_materials WHERE tenant_id=$1),(SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type='source_registration.connection_saved')`, b.TenantID).Scan(&rows, &audits); err != nil || rows != 1 || audits != 1 {
		t.Fatalf("failed operations left material/audit residue: %d/%d %v", rows, audits, err)
	}
	input.ExpectedRevision = 2
	rotated, err := save(actor, input)
	if err != nil || rotated.CredentialRevision != 3 {
		t.Fatal("material rotation", err)
	}
	err = persistence.WithTenantTx(ctx, worker, b.TenantID, func(tx pgx.Tx) error { _, err := service.ReadCurrent(ctx, tx, current); return err })
	if err == nil {
		t.Fatal("stale registration reopened old material after rotation")
	}
	items, err = registrationService.ListSources(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.SourceID == current.SourceID && item.QueryCapability["verification"] == "verified" {
			t.Fatal("new credential generation inherited old query proof")
		}
	}

	t.Log("actual TLS Basic probe + SQL: sealed version, conflict/no probe, denied credential, denied role, immutable materials, tenant RLS and one audit passed")
}

func TestSourceManagedCollectorActivationPaths(t *testing.T) {
	ctx, db, worker, b := sp05Database(t)
	_ = worker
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
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "activation-admin", Roles: []auth.Role{auth.PlatformAdmin}}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,$3,'platform_admin')`, b.TenantID, uuid.New(), actor.Subject); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	registrations, _ := source.NewService(api, nil)
	register := func(name string) (source.SourceRegistration, error) {
		return registerSourceInTenant(ctx, api, registrations, actor, source.RegisterCommand{SourceType: "kubernetes", InstanceKey: name, ClusterID: &b.ClusterID, AuthRef: "openbao://activation/" + name, AllowedSchemas: []string{"finding-envelope/v2"}, BackendLogicalID: name, DataScopeMapping: source.DataScopeMapping{Scopes: map[string][]string{"cluster": {b.ClusterUID}, "namespace": {"apps"}}}})
	}
	first, err := register("first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := register("second")
	if err != nil {
		t.Fatal(err)
	}
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"uid": b.ClusterUID}})
	}))
	defer backend.Close()
	allowed, _ := egress.AllowedCIDRs("127.0.0.1/32")
	connections := source.ConnectionService{Pool: api, Sealer: modelconnection.SealerFromProtector(&fixtureModelProtector{}), Allowed: allowed}
	input := source.ConnectionInput{ExpectedRevision: 1, Endpoint: backend.URL, Mode: "bearer", Token: "header.payload.signature", LeaseNamespace: "apps", LeaseName: "lease", CAPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw}))}
	save := func() error {
		return persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error { _, err := connections.Save(ctx, tx, actor, first.SourceID, input); return err })
	}
	if err := save(); !errors.Is(err, source.ErrCollectorConflict) {
		t.Fatal("material save took over another collector", err)
	}
	err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
		_, err := registrations.UpdateRegistration(ctx, tx, actor, second.SourceID, source.SourceUpdateCommand{ExpectedRevision: 1, Status: "disabled"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if _, err := register("third"); !errors.Is(err, source.ErrCollectorConflict) {
		t.Fatal("new registration bypassed active managed collector", err)
	}
	err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
		_, err := registrations.UpdateRegistration(ctx, tx, actor, second.SourceID, source.SourceUpdateCommand{ExpectedRevision: 2, Status: "active"})
		return err
	})
	if !errors.Is(err, source.ErrCollectorConflict) {
		t.Fatal("reenable bypassed collector conflict", err)
	}
	err = persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
		_, err := registrations.RollbackRegistration(ctx, tx, actor, second.SourceID, source.SourceRegistrationRollbackCommand{ExpectedRevision: 2, TargetRevision: 1})
		return err
	})
	if !errors.Is(err, source.ErrCollectorConflict) {
		t.Fatal("rollback bypassed collector conflict", err)
	}
	var revision int
	var status string
	if err := db.QueryRowContext(ctx, `SELECT revision,status FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, second.SourceID).Scan(&revision, &status); err != nil || revision != 2 || status != "disabled" {
		t.Fatal("rejected activation mutated source", revision, status, err)
	}
	t.Log("actual SQL: material save, new registration, reenable and rollback cannot take over active managed collector")
}
