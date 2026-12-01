package integration

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/auth"
	"ops-platform/internal/modelconnection"
	"ops-platform/internal/notification"
	"ops-platform/internal/persistence"
)

func TestNotificationReviewConcurrencyBacklogAndRevocation(t *testing.T) {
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
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		once.Do(func() { close(entered); <-release })
		w.WriteHeader(200)
		w.Write([]byte("private-webhook-secret"))
	}))
	defer server.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	protector := modelconnection.SealerFromProtector(&fixtureModelProtector{})
	allow, _ := notification.AllowedCIDRs("127.0.0.1/32")
	adminService, err := notification.NewService(api, protector, allow, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	dispatcher, err := notification.NewService(worker, protector, allow, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.RequestContext{TenantID: b.TenantID, Subject: "notification-review", Roles: []auth.Role{auth.PlatformAdmin}}
	channel, err := adminService.CreateChannel(ctx, actor, "review", server.URL+"/private-hook")
	if err != nil {
		t.Fatal(err)
	}
	rollbackMarker := errors.New("simulate outer ledger rollback")
	if err := persistence.WithTenantTx(ctx, api, b.TenantID, func(tx pgx.Tx) error {
		if _, err := adminService.InTransaction(tx).CreateChannel(ctx, actor, "rolled-back", server.URL+"/rollback"); err != nil {
			return err
		}
		return rollbackMarker
	}); !errors.Is(err, rollbackMarker) {
		t.Fatal(err)
	}
	channels, err := adminService.ListChannels(ctx, actor)
	if err != nil || len(channels) != 1 {
		t.Fatalf("notification business escaped ledger rollback: %d %v", len(channels), err)
	}
	serviceID := uuid.New()
	canonical := "k8s+v1://" + b.TenantID.String() + "/" + b.ClusterUID + "/core/Pod/notification-review"
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,ARRAY['apps'],'review','test','review','review','review')`, b.TenantID, serviceID, b.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) VALUES($1,$2,$3,'apps','review','Pod')`, b.TenantID, serviceID, canonical); err != nil {
		t.Fatal(err)
	}
	route, err := adminService.CreateRoute(ctx, actor, serviceID, channel.ChannelID, []string{"warning"})
	if err != nil {
		t.Fatal(err)
	}
	// More than a full queue of older, nonmatching incidents must not starve this route.
	for range 12 {
		id := seedNotifiableIncident(t, ctx, db, b.TenantID, b.ClusterUID, canonical)
		if _, err = db.ExecContext(ctx, `UPDATE finding.records f SET payload=jsonb_set(payload,'{severity}','"critical"') FROM incident.finding_links l WHERE l.tenant_id=f.tenant_id AND l.finding_id=f.finding_id AND l.incident_id=$1`, id); err != nil {
			t.Fatal(err)
		}
	}
	incident := seedNotifiableIncident(t, ctx, db, b.TenantID, b.ClusterUID, canonical)
	tenants := func(context.Context) ([]uuid.UUID, error) { return []uuid.UUID{b.TenantID}, nil }
	short, cancelShort := context.WithTimeout(ctx, 100*time.Millisecond)
	if err := dispatcher.RunPass(short, tenants); err != nil {
		t.Fatal(err)
	}
	cancelShort()
	if calls.Load() != 0 {
		t.Fatal("started delivery without receipt deadline budget")
	}
	first := make(chan error, 1)
	go func() { first <- dispatcher.RunPass(ctx, tenants) }()
	select {
	case <-entered:
	case err := <-first:
		t.Fatalf("first pass ended before delivery: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("matching incident starved")
	}
	second := make(chan error, 1)
	go func() { second <- dispatcher.RunPass(ctx, tenants) }()
	select {
	case err := <-second:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second worker blocked on claimed delivery")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("concurrent sends=%d", calls.Load())
	}
	deliveries, err := adminService.ListDeliveries(ctx, actor, 100)
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("receipts=%v error=%v", deliveries, err)
	}
	if deliveries[0].IncidentID == nil || *deliveries[0].IncidentID != incident || deliveries[0].ResponseSummary != "http 200" {
		t.Fatalf("wrong receipt %+v", deliveries[0])
	}
	// One active warning must not hide a disabled source's critical finding.
	mixedService, disabledSource := uuid.New(), uuid.New()
	mixedCanonical := canonical + "-mixed"
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_services(tenant_id,service_id,cluster_uid,namespace_scope,name,environment,team,created_by,updated_by) VALUES($1,$2,$3,ARRAY['apps'],'mixed-review','test','review','review','review')`, b.TenantID, mixedService, b.ClusterUID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) VALUES($1,$2,$3,'apps','mixed','Pod')`, b.TenantID, mixedService, mixedCanonical); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.source_registrations(tenant_id,source_id,cluster_id,source_type,instance_key,auth_ref,backend_logical_id,data_scope_mapping,status) SELECT tenant_id,$3,cluster_id,source_type,'mixed-disabled','openbao://review/disabled','mixed-disabled',data_scope_mapping,'disabled' FROM platform.source_registrations WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID, disabledSource); err != nil {
		t.Fatal(err)
	}
	mixedIncident := seedNotifiableIncident(t, ctx, db, b.TenantID, b.ClusterUID, mixedCanonical)
	mixedFinding := uuid.New()
	if _, err = db.ExecContext(ctx, `INSERT INTO finding.records(tenant_id,finding_id,source_id,cluster_id,schema_version,event_id,payload,observed_at,resource_canonical_id,namespace,cluster_uid,lifecycle_state) SELECT f.tenant_id,$3::uuid,$4::uuid,f.cluster_id,f.schema_version,$3::uuid::text,jsonb_set(f.payload,'{severity}','"critical"'),f.observed_at,f.resource_canonical_id,f.namespace,f.cluster_uid,'firing' FROM finding.records f JOIN incident.finding_links l USING(tenant_id,finding_id) WHERE l.tenant_id=$1 AND l.incident_id=$2`, b.TenantID, mixedIncident, mixedFinding, disabledSource); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `INSERT INTO incident.finding_links(tenant_id,incident_id,finding_id) VALUES($1,$2,$3)`, b.TenantID, mixedIncident, mixedFinding); err != nil {
		t.Fatal(err)
	}
	if _, err = adminService.CreateRoute(ctx, actor, mixedService, channel.ChannelID, []string{"critical"}); err != nil {
		t.Fatal(err)
	}
	if err = dispatcher.RunPass(ctx, tenants); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("disabled source influenced critical route")
	}
	disabled := "disabled"
	updated, err := adminService.UpdateChannel(ctx, actor, channel.ChannelID, 1, &disabled, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = adminService.Retry(ctx, actor, deliveries[0].DeliveryID); !errors.Is(err, notification.ErrConflict) {
		t.Fatalf("disabled channel retried: %v", err)
	}
	active := "active"
	if _, err = adminService.UpdateChannel(ctx, actor, channel.ChannelID, updated.Revision, &active, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.notification_routes SET status='disabled' WHERE tenant_id=$1 AND route_id=$2`, b.TenantID, route.RouteID); err != nil {
		t.Fatal(err)
	}
	if _, err = adminService.Retry(ctx, actor, deliveries[0].DeliveryID); !errors.Is(err, notification.ErrConflict) {
		t.Fatalf("disabled route retried: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.notification_routes SET status='active' WHERE tenant_id=$1 AND route_id=$2`, b.TenantID, route.RouteID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled' WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = adminService.Retry(ctx, actor, deliveries[0].DeliveryID); !errors.Is(err, notification.ErrConflict) {
		t.Fatalf("disabled source retried: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='active' WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `DELETE FROM platform.business_service_resources WHERE tenant_id=$1 AND service_id=$2`, b.TenantID, serviceID); err != nil {
		t.Fatal(err)
	}
	if _, err = adminService.Retry(ctx, actor, deliveries[0].DeliveryID); !errors.Is(err, notification.ErrConflict) {
		t.Fatalf("unlinked ownership retried: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatal("revoked target received notification")
	}
	// Cancellation after the receiver sees a request must retain an unknown receipt.
	if _, err = db.ExecContext(ctx, `INSERT INTO platform.business_service_resources(tenant_id,service_id,canonical_id,namespace,name,kind) VALUES($1,$2,$3,'apps','review','Pod')`, b.TenantID, serviceID, canonical); err != nil {
		t.Fatal(err)
	}
	cancelEntered := make(chan struct{})
	cancelServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(cancelEntered)
		<-r.Context().Done()
	}))
	defer cancelServer.Close()
	cancelChannel, err := adminService.CreateChannel(ctx, actor, "cancel-review", cancelServer.URL+"/hook")
	if err != nil {
		t.Fatal(err)
	}
	cancelRoute, err := adminService.CreateRoute(ctx, actor, serviceID, cancelChannel.ChannelID, []string{"warning"})
	if err != nil {
		t.Fatal(err)
	}
	cancelDispatcher, err := notification.NewService(worker, protector, allow, cancelServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	run, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	cancelled := make(chan error, 1)
	go func() { cancelled <- cancelDispatcher.RunPass(run, tenants) }()
	select {
	case <-cancelEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel delivery not started")
	}
	cancelRun()
	select {
	case err := <-cancelled:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel receipt did not finish")
	}
	var state string
	if err = db.QueryRowContext(ctx, `SELECT state FROM platform.notification_deliveries WHERE tenant_id=$1 AND incident_id=$2 AND route_id=$3`, b.TenantID, incident, cancelRoute.RouteID).Scan(&state); err != nil || state != "unknown" {
		t.Fatalf("cancel outcome %s error %v", state, err)
	}
}

type notificationCompletionFailure struct {
	persistence.TxBeginner
	calls int
}

func (p *notificationCompletionFailure) Begin(ctx context.Context) (pgx.Tx, error) {
	p.calls++
	if p.calls > 1 {
		return nil, errors.New("injected completion database outage")
	}
	return p.TxBeginner.Begin(ctx)
}

func TestNotificationOneShotClaimCancellationAndCompletionFailure(t *testing.T) {
	ctx, db, pool, b := sp05Database(t)
	scope := persistence.Scope{TenantID: b.TenantID, Subject: "review", Operation: "notification-test-once", NoRedispatch: true}
	digest := persistence.Digest("sha256:" + strings.Repeat("a", 64))
	response := persistence.StoredResponse{Status: 200, ContentType: "application/json", Headers: map[string]string{}, Body: []byte(`{"ok":true}`)}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	calls := 0
	if _, err := persistence.DispatchExecutionOnce(cancelled, pool, scope, "before-admission", digest, func(context.Context) (persistence.StoredResponse, error) { calls++; return response, nil }); err == nil || calls != 0 {
		t.Fatal("cancelled admission sent")
	}
	admitted, cancelAdmitted := context.WithCancel(ctx)
	defer cancelAdmitted()
	decision, err := persistence.DispatchExecutionOnce(admitted, pool, scope, "after-admission", digest, func(completion context.Context) (persistence.StoredResponse, error) {
		calls++
		cancelAdmitted()
		if completion.Err() != nil {
			t.Fatal("admitted completion inherited cancellation")
		}
		return response, nil
	})
	if err != nil || decision.Kind != persistence.DecisionReplay {
		t.Fatalf("cancelled completion not recorded: %+v %v", decision, err)
	}
	if _, err = persistence.DispatchExecutionOnce(ctx, pool, scope, "after-admission", digest, func(context.Context) (persistence.StoredResponse, error) { calls++; return response, nil }); err != nil || calls != 1 {
		t.Fatal("cancelled response caused another send")
	}
	broken := &notificationCompletionFailure{TxBeginner: pool}
	decision, err = persistence.DispatchExecutionOnce(ctx, broken, scope, "completion-outage", digest, func(context.Context) (persistence.StoredResponse, error) { calls++; return response, nil })
	if err == nil || !decision.ExecutionUnknown {
		t.Fatalf("completion outage not uncertain: %+v %v", decision, err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE platform.idempotency_request_ledger SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE tenant_id=$1 AND state='in_progress'`, b.TenantID); err != nil {
		t.Fatal(err)
	}
	decision, err = persistence.DispatchExecutionOnce(ctx, pool, scope, "completion-outage", digest, func(context.Context) (persistence.StoredResponse, error) { calls++; return response, nil })
	if err != nil || !decision.ExecutionUnknown || calls != 2 {
		t.Fatalf("completion outage redispatched: calls=%d %+v %v", calls, decision, err)
	}
}
