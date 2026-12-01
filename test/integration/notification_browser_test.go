package integration

import (
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNotificationNativeBrowserWrites(t *testing.T) {
	output := os.Getenv("OPS_NOTIFICATION_BROWSER_OUTPUT")
	if output == "" {
		t.Skip("explicit isolated browser output required")
	}
	ctx, db, worker, b := sp05DatabaseTimed(t, 5*time.Minute)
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
	var received sync.Map
	receiver := isolatedReceiver(t, &received, func(w http.ResponseWriter) { w.WriteHeader(200) })
	foundation := newNotificationFoundation(t, ctx, db, api, worker, b.TenantID, b.ClusterUID)
	// The fixture explicitly grants both administration and this operational scope.
	scope := `{"clusterUids":["` + b.ClusterUID + `"],"namespaces":["apps"]}`
	if _, err = db.ExecContext(ctx, `INSERT INTO identity.role_grants(tenant_id,user_id,binding_id,role,scope,authorization_version,status) VALUES($1,$2,$3,'operator',$4::jsonb,1,'active')`, b.TenantID, foundation.admin.userID, uuid.New(), scope); err != nil {
		t.Fatal(err)
	}
	serviceID := uuid.New()
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,ARRAY['apps'],'browser-route-service','test','review','review','review')`, b.TenantID, serviceID, b.ClusterUID); err != nil {
		t.Fatal(err)
	}
	runBusinessServiceBrowser(t, foundation.client.handler, *foundation.admin, map[string]any{"password": foundation.password, "totpSecret": foundation.secret, "endpoint": receiver.URL + "/private-hook", "clusterUid": b.ClusterUID}, output, "notification-browser.mjs")
	var channels, routes, attempts int
	if err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM platform.notification_channels WHERE tenant_id=$1),(SELECT count(*) FROM platform.notification_routes WHERE tenant_id=$1),(SELECT max(attempt) FROM platform.notification_deliveries WHERE tenant_id=$1)`, b.TenantID).Scan(&channels, &routes, &attempts); err != nil || channels != 1 || routes != 1 || attempts != 2 {
		t.Fatalf("browser persistence %d/%d/%d error=%v", channels, routes, attempts, err)
	}
}
