package integration

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/resourcestore"
	"ops-platform/internal/source"
	"os"
	"testing"
	"time"
)

func TestSourceCollectionObservationProjections(t *testing.T) {
	ctx, db, worker, b := sp05Database(t)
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
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.role_bindings(tenant_id,binding_id,subject,role_name) VALUES($1,$2,'collection-review','platform_admin')`, b.TenantID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	service, err := source.NewService(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "collection-review", Roles: []auth.Role{auth.PlatformAdmin}}
	check := func(want string) {
		t.Helper()
		rows, err := service.ListSources(ctx, actor)
		if err != nil || len(rows) != 1 {
			t.Fatalf("list %v %v", rows, err)
		}
		if rows[0].Collection == nil || rows[0].Collection.State != want {
			t.Fatalf("want %s got %+v", want, rows[0].Collection)
		}
	}
	check("pending")
	store := resourcestore.Repository{Pool: worker, ExpectedRevision: 1, BackendLogicalID: "sp05-native", CollectorID: uuid.New()}
	now := time.Now().UTC()
	state := kubernetes.GVRState{LastListCompletedAt: now, LastConnectivityProbeAt: now, WatchConnected: true, WatchContinuous: true}
	for _, gvr := range kubernetes.CoreRequiredGVRs() {
		if err := store.ObserveCoverage(ctx, b.TenantID.String(), b.SourceID.String(), gvr, state); err != nil {
			t.Fatal(err)
		}
	}
	check("observing")
	state.WatchConnected = false
	if err := store.ObserveCoverage(ctx, b.TenantID.String(), b.SourceID.String(), kubernetes.CoreRequiredGVRs()[0], state); err != nil {
		t.Fatal(err)
	}
	check("degraded")
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET revision=revision+1 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	check("pending") // Old-revision coverage remains stored but cannot qualify this revision.
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	check("disabled")
}
