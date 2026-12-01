package integration

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"ops-platform/internal/analytics"
	"ops-platform/internal/assistant"
	"ops-platform/internal/graph"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/integrations/kubernetes"
	"ops-platform/internal/investigation"
	"ops-platform/internal/persistence"
	"ops-platform/internal/resource"
	"ops-platform/internal/resourcestore"
)

// Labelled SQL fixture timestamps test the proof algorithm and runtime roles;
// the separate mature Worker run supplies actual collection-time evidence.
func TestResourceHistoryCoverageDatabaseAndRoles(t *testing.T) {
	for _, kind := range []string{"Pod", "Node"} {
		t.Run(kind, func(t *testing.T) {
			ctx, db, worker, b, repo, jobs := assistantExtendedFixture(t)
			now := time.Now().UTC().Truncate(time.Second)
			start := now.Add(-80 * time.Second)
			id := resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: b.ClusterUID, APIGroup: "core", Kind: kind, StableID: uuid.NewString()}.String()
			parsed, _ := resource.ParseCanonicalID(id)
			object := unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": kind, "metadata": map[string]any{"uid": parsed.StableID, "name": "coverage-fixture", "namespace": func() string {
				if kind == "Node" {
					return ""
				}
				return "apps"
			}(), "resourceVersion": "1"}, "status": map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "False"}}}}}
			object, err := kubernetes.Project(object, start)
			if err != nil {
				t.Fatal(err)
			}
			state := kubernetes.GVRState{LastListCompletedAt: start, LastConnectivityProbeAt: start, WatchConnected: true, WatchContinuous: true}
			store := resourcestore.Repository{Pool: worker, ExpectedRevision: 1, BackendLogicalID: "sp05-native"}
			snap := kubernetes.Snapshot{Objects: []unstructured.Unstructured{object}, State: state}
			if _, err := store.SyncSnapshot(ctx, b.TenantID.String(), b.SourceID.String(), b.ClusterUID, kind, "core", snap, snap, nil); err != nil {
				t.Fatal(err)
			}
			for i, uid := range []string{parsed.StableID, uuid.NewString()} {
				at := start.Add(40 * time.Second)
				event := unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Event", "metadata": map[string]any{"uid": uuid.NewString(), "name": "attributed-event-" + string(rune('a'+i)), "namespace": "apps", "resourceVersion": "1"}, "involvedObject": map[string]any{"uid": uid, "kind": kind}, "lastTimestamp": start.Add(-time.Minute).Format(time.RFC3339Nano), "reason": "NativeFixture"}}
				event, err := kubernetes.Project(event, at)
				if err != nil {
					t.Fatal(err)
				}
				snapshot := kubernetes.Snapshot{Objects: []unstructured.Unstructured{event}, State: state}
				if _, err := store.SyncSnapshot(ctx, b.TenantID.String(), b.SourceID.String(), b.ClusterUID, "Event", "core", snapshot, snapshot, nil); err != nil {
					t.Fatal(err)
				}
			}
			var digest string
			if err := db.QueryRowContext(ctx, `SELECT source_scope_digest FROM platform.resource_observations WHERE tenant_id=$1 AND canonical_id=$2`, b.TenantID, id).Scan(&digest); err != nil {
				t.Fatal(err)
			}
			collector := uuid.New()
			listed := start.Add(-time.Second)
			for _, gvr := range kubernetes.CoreRequiredGVRs() {
				for n := 0; n <= 8; n++ {
					at := start.Add(time.Duration(n) * 10 * time.Second)
					if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,observed_at,last_list_at,watch_connected,watch_continuous,has_error,collector_id,source_scope_digest,last_probe_at,checkpoint_kind) VALUES($1,$2,1,$3,$4,$5,true,true,false,$6,$7,$4,'heartbeat')`, b.TenantID, b.SourceID, gvr.Key(), at, listed, collector, digest); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO platform.history_recording_origins(tenant_id,recording_started_at) VALUES($1,$2)`, b.TenantID, start); err != nil {
				t.Fatal(err)
			}
			grant, err := (graph.Authorization{Pool: repo.Pool}).Effective(ctx, b.TenantID.String(), "assistant-owner", b.ClusterUID)
			if err != nil {
				t.Fatal(err)
			}
			scope := analytics.CloneScope(grant)
			scope.Namespaces = []string{"apps"}
			scope.Resources = []string{id}
			scope.ClusterScoped = kind == "Node"
			if kind == "Node" {
				scope.Namespaces = []string{}
			}
			window := analytics.QueryTimeRange{From: start.Add(20 * time.Second), To: start.Add(60 * time.Second), Timezone: "UTC"}
			rc := assistant.ResourceContext{SchemaVersion: "resource-investigation-context/v1", ContextID: uuid.New(), TenantID: b.TenantID.String(), OwnerSubject: "assistant-owner", ClusterUID: b.ClusterUID, Resources: []assistant.Candidate{{CanonicalID: id, Kind: kind, Name: "coverage-fixture", Namespace: func() string {
				if kind == "Node" {
					return ""
				}
				return "apps"
			}(), ObservedAt: start}}, Symptom: "labelled coverage fixture", TimeRange: assistant.TimeRange{From: window.From, To: window.To, Timezone: "UTC"}, ResolvedAt: now, ObservationRevision: graph.Revision{OwnerEpoch: 1, GraphGeneration: 1}, GrantSnapshotDigest: graph.ScopeDigest(grant), ExecutionScope: scope, ExecutionScopeDigest: graph.ScopeDigest(scope)}
			rc.ContextDigest = graph.ScopeDigest(rc)
			conversation, err := repo.Create(ctx, assistant.Conversation{TenantID: b.TenantID, OwnerSubject: rc.OwnerSubject, Title: "Coverage fixture", Mode: "troubleshoot", AuthorizationDomain: "operational", ClusterUID: b.ClusterUID, Binding: assistant.ConversationBinding{Timezone: "UTC", ResourceContext: &rc, Selection: analytics.Selection{Namespaces: []string{"apps"}, IncludeClusterScoped: scope.ClusterScoped}}})
			if err != nil {
				t.Fatal(err)
			}
			repo.FaultChainEnabled = true
			request := investigation.FaultChainRequest{SchemaVersion: "fault-chain-request/v2", TargetCanonicalID: id, Fault: window, MaxEdges: 4}
			turn, err := repo.Submit(ctx, b.TenantID, conversation.ConversationID, rc.OwnerSubject, "coverage-fixture", assistant.SubmitMessage{Message: "读取历史", ExpectedConversationRevision: conversation.Revision, FaultChainRequest: &request})
			if err != nil {
				t.Fatal(err)
			}
			job, err := jobs.Get(ctx, b.TenantID, turn.JobID)
			if err != nil {
				t.Fatal(err)
			}
			lease, err := jobs.Claim(ctx, b.TenantID, "history-coverage-fixture", time.Minute)
			if err != nil || lease.JobID != job.JobID {
				t.Fatal("claim", err)
			}
			adapter := httpapi.AssistantTools{Legacy: httpapi.InvestigationTools{SP04: &httpapi.SP04Handlers{Pool: repo.Pool}}}
			args, _ := json.Marshal(map[string]any{"canonicalId": id, "windowRole": "fault"})
			for _, tool := range []string{"resource_history", "resource_changes", "resource_findings"} {
				result, err := adapter.Invoke(ctx, job, tool, args)
				if err != nil || result.Partial {
					t.Fatalf("complete %s marked partial: %+v %v", tool, result, err)
				}
				if tool == "resource_history" {
					raw, _ := json.Marshal(result.Data)
					var history investigation.ResourceHistory
					json.Unmarshal(raw, &history)
					if len(history.Events) != 1 || history.Events[0].EventAt == nil || !history.Events[0].EventAt.Equal(start.Add(-time.Minute)) {
						t.Fatal("native event time was lost or used as the observation window", history.Events)
					}
					if !history.Complete || len(history.Baselines) != 1 || len(history.Records) != 0 || len(history.Events) != 1 || len(history.CoverageProofs) != 1 || history.CoverageProofs[0].Status != "complete" {
						t.Fatalf("unchanged baseline not proven: %+v", history)
					}
				}
			}
			// A producer's recorded disconnect splits an otherwise healthy window.
			if _, err := db.ExecContext(ctx, `INSERT INTO platform.resource_observation_coverage(tenant_id,source_id,source_revision,gvr,observed_at,last_list_at,watch_connected,watch_continuous,has_error,collector_id,source_scope_digest,last_probe_at,checkpoint_kind) VALUES($1,$2,1,'/v1/pods',$3,$4,false,false,true,$5,$6,$3,'state')`, b.TenantID, b.SourceID, start.Add(45*time.Second), listed, collector, digest); err != nil {
				t.Fatal(err)
			}
			result, err := adapter.Invoke(ctx, job, "resource_history", args)
			if err != nil || !result.Partial {
				t.Fatal("disconnect hidden", result, err)
			}
			if err := persistence.WithTenantTx(ctx, worker, uuid.New(), func(tx pgx.Tx) error {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM platform.resource_observation_coverage WHERE source_id=$1`, b.SourceID).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Fatal("coverage crossed tenant")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			denied := persistence.WithTenantTx(ctx, worker, b.TenantID, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `INSERT INTO platform.history_recording_origins(tenant_id,recording_started_at) VALUES($1,clock_timestamp()-interval '1 year') ON CONFLICT DO NOTHING`, b.TenantID)
				return err
			})
			var permission *pgconn.PgError
			if !errors.As(denied, &permission) || permission.Code != "42501" {
				t.Fatalf("worker recording origin privilege: %v", denied)
			}

			if _, err := db.ExecContext(ctx, `UPDATE platform.source_registrations SET status='disabled',revision=revision+1 WHERE tenant_id=$1 AND source_id=$2`, b.TenantID, b.SourceID); err != nil {
				t.Fatal(err)
			}
			closing := resourcestore.Repository{Pool: worker, ExpectedRevision: 1, BackendLogicalID: "sp05-native", CollectorID: collector, CoverageKind: "stop"}
			gvr := kubernetes.GVR{Version: "v1", Resource: "pods"}
			if err := closing.ObserveCoverage(ctx, b.TenantID.String(), b.SourceID.String(), gvr, kubernetes.GVRState{WatchConnected: true, WatchContinuous: true}); err != nil {
				t.Fatal("disabled collector closure rejected", err)
			}
			var connected, continuous, unhealthy bool
			if err := db.QueryRowContext(ctx, `SELECT watch_connected,watch_continuous,has_error FROM platform.resource_observation_coverage WHERE tenant_id=$1 AND source_id=$2 AND collector_id=$3 AND checkpoint_kind='stop'`, b.TenantID, b.SourceID, collector).Scan(&connected, &continuous, &unhealthy); err != nil || connected || continuous || !unhealthy {
				t.Fatal("stop record attested coverage", err)
			}
			closing.CollectorID = uuid.New()
			if err := closing.ObserveCoverage(ctx, b.TenantID.String(), b.SourceID.String(), gvr, kubernetes.GVRState{}); err == nil {
				t.Fatal("unknown collector closed another proof")
			}
			if _, err := adapter.Invoke(ctx, job, "resource_history", args); err == nil {
				t.Fatal("withdrawn provenance still readable")
			}
		})
	}

}
