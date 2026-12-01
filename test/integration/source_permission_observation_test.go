package integration

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/evidence"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/persistence"
	"ops-platform/internal/source"
)

func TestSourcePermissionReceiptsAreRevisionBoundImmutableAndTenantScoped(t *testing.T) {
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
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,'permission-review','platform_admin')`, b.TenantID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	service, err := source.NewService(api, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "permission-review", Roles: []auth.Role{auth.PlatformAdmin}}
	check := func(want string) {
		t.Helper()
		rows, err := service.ListSources(ctx, actor)
		if err != nil || len(rows) != 1 {
			t.Fatalf("list count=%d error=%v", len(rows), err)
		}
		if rows[0].Permission == nil || rows[0].Permission.State != want {
			t.Fatalf("want %s got %+v", want, rows[0].Permission)
		}
		credentialState := map[string]string{"pending": "pending", "passed": "effective", "expired": "stale", "unknown": "unavailable", "failed": "unavailable", "disabled": "disabled"}[want]
		if rows[0].Credential == nil || rows[0].Credential.State != credentialState {
			t.Fatalf("permission %s credential %+v", want, rows[0].Credential)
		}

	}
	binding, err := (evidence.Repository{Pool: worker}).RegisteredBinding(ctx, evidence.Binding{Tenant: b.TenantID.String(), SourceID: b.SourceID.String(), Revision: 1, SourceType: "kubernetes", BackendLogicalID: "sp05-native"})
	if err != nil {
		t.Fatal(err)
	}
	binding.Endpoint = "https://permission-fixture.invalid"
	identity := kubernetes.CredentialIdentity{Digest: evidence.Digest([]byte("fixture-only-credential")), ExpiresAt: time.Now().Add(time.Hour)}
	now := time.Now().UTC()
	until := now.Add(time.Minute)
	report := kubernetes.PermissionReport{State: "passed", Reason: "readonly_scope_verified", CheckedAt: now, ValidUntil: &until, NamespacesChecked: 1, ResourceChecks: 51}
	check("pending")
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, report); err != nil {
		t.Fatal(err)
	}
	check("passed")
	if err = source.RecordPermissionCheck(ctx, api, binding, identity, report); err == nil {
		t.Fatal("API role inserted a permission receipt")
	}
	for _, mutation := range []string{`UPDATE platform.source_permission_checks SET reason='invalid_review' WHERE tenant_id=$1`, `DELETE FROM platform.source_permission_checks WHERE tenant_id=$1`} {
		if _, err = db.ExecContext(ctx, mutation, b.TenantID); err == nil {
			t.Fatal("immutable receipt changed")
		}
	}
	var count int
	if err = persistence.WithTenantTx(ctx, worker, uuid.New(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM platform.source_permission_checks`).Scan(&count)
	}); err != nil || count != 0 {
		t.Fatalf("tenant isolation count=%d error=%v", count, err)
	}
	invalid := report
	invalid.ValidUntil = nil
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, invalid); err == nil {
		t.Fatal("passed receipt accepted without expiry")
	}
	past := now.Add(-time.Minute)
	report.CheckedAt = now.Add(-2 * time.Minute)
	report.ValidUntil = &past
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, report); err != nil {
		t.Fatal(err)
	}
	check("expired")
	report.State, report.Reason, report.ValidUntil = "unknown", "review_incomplete", nil
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, report); err != nil {
		t.Fatal(err)
	}
	check("unknown")
	report.State, report.Reason = "failed", "excess_permission"
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, report); err != nil {
		t.Fatal(err)
	}
	check("failed")
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET revision=revision+1,credential_revision=credential_revision+1 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	check("pending")
	if err = source.RecordPermissionCheck(ctx, worker, binding, identity, report); !errors.Is(err, source.ErrRevisionConflict) {
		t.Fatalf("old revision accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	check("disabled")
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM audit.records WHERE tenant_id=$1 AND event_type='source.readonly_checked'`, b.TenantID).Scan(&count); err != nil || count != 4 {
		t.Fatalf("audit count=%d error=%v", count, err)
	}
}
