package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"ops-platform/internal/analytics"
	"ops-platform/internal/assistant"
	"ops-platform/internal/auth"
	"ops-platform/internal/graph"
	"ops-platform/internal/httpapi"
	"ops-platform/internal/modelprofile"
	"ops-platform/internal/resource"
	"ops-platform/internal/source"
)

// Actual API-assigned identities, process exit, node liveness loss and collected
// Victoria data. Neither an invented Node status nor imported synthetic samples.
func TestAssistantActualFaultEvidence(t *testing.T) {
	if os.Getenv("OPS_ASSISTANT_FAULT_EVIDENCE") != "1" {
		t.Skip("owned actual fault environment required")
	}
	cfg, _, end, _ := readAssistantLiveSource(t)
	output := filepath.Dir(os.Getenv("OPS_ASSISTANT_EVALUATION_OUTPUT"))
	var setup struct {
		NodeUID      string `json:"nodeUID"`
		PausedWorker string `json:"pausedWorker"`
	}
	raw, err := os.ReadFile(filepath.Join(output, "actual-fault-setup.json"))
	if err != nil || json.Unmarshal(raw, &setup) != nil {
		t.Fatal("actual fault setup unavailable")
	}
	assistantRealRuntime(t, true, func(ctx context.Context, db *sql.DB, pool *pgxpool.Pool, b source.BoundSourceContext, repo assistant.Repository, profile modelprofile.Profile, trace *assistantEvaluationTrace, h *httpapi.SP04Handlers) {
		var pod struct {
			Metadata struct {
				UID string `json:"uid"`
			} `json:"metadata"`
			Status struct {
				ContainerStatuses []struct {
					RestartCount int `json:"restartCount"`
				} `json:"containerStatuses"`
			} `json:"status"`
		}
		if json.Unmarshal(sp04Kubectl(t, ctx, nil, "get", "pod", "fault-pod", "-n", cfg.Namespace, "-o", "json"), &pod) != nil || pod.Metadata.UID == "" || len(pod.Status.ContainerStatuses) != 1 || pod.Status.ContainerStatuses[0].RestartCount < 1 {
			t.Fatal("actual restart identity unavailable")
		}
		scopeRaw, _ := json.Marshal(map[string]any{"clusterUids": []string{cfg.ClusterUID}, "namespaces": []string{}})
		account := newNativeHoldAccount(t, ctx, db, h.Pool.(*pgxpool.Pool), b.TenantID, "operator", string(scopeRaw))
		requestCtx := auth.WithRequestContext(account.ctx, auth.RequestContext{TenantID: b.TenantID, Subject: account.subject, Roles: []auth.Role{auth.Operator}, ClusterScopes: []uuid.UUID{b.ClusterID}, RequestID: uuid.NewString()})
		receipts := []map[string]any{}
		defer func() {
			raw, _ := json.MarshalIndent(map[string]any{"schemaVersion": "actual-fault-investigation/v1", "fixtureOnly": false, "actualModel": profile.ModelID, "nativeAuthorization": true, "turns": receipts}, "", "  ")
			if err := os.WriteFile(filepath.Join(output, "actual-investigations.json"), append(raw, '\n'), 0644); err != nil {
				t.Error(err)
			}
		}()
		var before int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM incident.records WHERE tenant_id=$1`, b.TenantID).Scan(&before); err != nil {
			t.Fatal(err)
		}
		for _, target := range []struct{ kind, name, uid, namespace, message, dataset string }{
			{"Pod", "fault-pod", pod.Metadata.UID, cfg.Namespace, "调查绑定 Pod。请读取当前状态、metrics.pod-restarts 的趋势和 logs.records 日志样例，使用平台冻结窗口及有效的查询规划。区分实际退出码与未确认根因，说明历史连续性和日志样本的局限。", "metrics.pod-restarts"},
			{"Node", setup.PausedWorker, setup.NodeUID, "", "调查绑定 Node。请读取当前 Ready 条件及 metrics.node-ready 的 aggregate 结果，使用冻结窗口。区分 Ready 未证实、kubelet 心跳丢失现象与未确认原因，不把缺失日志或网络采样当作正常。", "metrics.node-ready"},
		} {
			id := resource.CanonicalID{Domain: "k8s", Tenant: b.TenantID.String(), Scope: cfg.ClusterUID, APIGroup: "core", Kind: target.kind, StableID: target.uid}.String()
			resolved := assistantReadEntity(t, h, requestCtx, cfg.ClusterUID, id)
			grant, err := (graph.Authorization{Pool: h.Pool}).Effective(requestCtx, b.TenantID.String(), account.subject, cfg.ClusterUID)
			if err != nil {
				t.Fatal(err)
			}
			execution := analytics.CloneScope(grant)
			execution.Resources = []string{id}
			execution.Namespaces = []string{}
			execution.ClusterScoped = target.kind == "Node"
			selection := analytics.Selection{IncludeClusterScoped: execution.ClusterScoped}
			if target.namespace != "" {
				execution.Namespaces = []string{target.namespace}
				selection.Namespaces = []string{target.namespace}
			}
			to := end.Truncate(time.Second)
			rc := assistant.ResourceContext{SchemaVersion: "resource-investigation-context/v1", ContextID: uuid.New(), TenantID: b.TenantID.String(), OwnerSubject: account.subject, ClusterUID: cfg.ClusterUID, Resources: []assistant.Candidate{{CanonicalID: id, Kind: target.kind, Name: target.name, Namespace: target.namespace, ObservedAt: resolved.Nodes[0].UpdatedAt}}, Symptom: target.message, TimeRange: assistant.TimeRange{From: to.Add(-time.Minute), To: to, Timezone: "Asia/Shanghai"}, ResolvedAt: time.Now().UTC(), ObservationRevision: resolved.GraphRevision, GrantSnapshotDigest: graph.ScopeDigest(grant), ExecutionScope: execution, ExecutionScopeDigest: graph.ScopeDigest(execution)}
			rc.ContextDigest = graph.ScopeDigest(rc)
			conversation, err := repo.Create(requestCtx, assistant.Conversation{TenantID: b.TenantID, OwnerSubject: account.subject, Title: "actual fault " + target.kind, Mode: "troubleshoot", AuthorizationDomain: "operational", ClusterUID: cfg.ClusterUID, Binding: assistant.ConversationBinding{Timezone: "Asia/Shanghai", Selection: selection, ResourceContext: &rc}})
			if err != nil {
				t.Fatal(err)
			}
			revision := conversation.Revision
			var parent *uuid.UUID
			for index, message := range []string{target.message, "继续针对刚才同一个对象，重新读取当前状态和同一冻结窗口内已接入的指标；说明哪些是已观察事实，哪些根因和历史覆盖仍不能确认。"} {
				turn, err := repo.Submit(requestCtx, b.TenantID, conversation.ConversationID, account.subject, fmt.Sprintf("actual-fault-%s-%d", target.kind, index), assistant.SubmitMessage{Message: message, ExpectedConversationRevision: revision, ParentTurnID: parent})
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
				steps := []map[string]any{}
				rows, err := db.QueryContext(ctx, `SELECT step_id::text,args_digest,tool_name,state,error_code,result FROM investigation.steps WHERE tenant_id=$1 AND job_id=$2 AND tool_name<>'model' ORDER BY started_at,step_id`, b.TenantID, turn.JobID)
				if err != nil {
					t.Fatal(err)
				}
				metricRead, logRead := false, false
				failed := []string{}
				for rows.Next() {
					var stepID, argsDigest, name, state, code string
					var raw []byte
					if err := rows.Scan(&stepID, &argsDigest, &name, &state, &code, &raw); err != nil {
						t.Fatal(err)
					}
					var result struct {
						Data struct {
							Stored struct {
								Result analytics.QueryResult `json:"result"`
							} `json:"storedQueryResult"`
						} `json:"data"`
					}
					json.Unmarshal(raw, &result)
					if state == "succeeded" && name == "execute_analysis_query" {
						metricRead = metricRead || result.Data.Stored.Result.DatasetID == target.dataset
						if target.kind == "Node" && result.Data.Stored.Result.DatasetID == target.dataset {
							observed := result.Data.Stored.Result
							if observed.Status != "complete" || !observed.Exact || len(observed.Rows) != 1 || observed.Rows[0].Value != 0 {
								t.Fatalf("explicit observed Ready=false must be known zero, not no_data: %+v", observed)
							}
						}
						logRead = logRead || result.Data.Stored.Result.DatasetID == "logs.records"
					}
					if state != "succeeded" {
						failed = append(failed, name+":"+code)
					}
					step := map[string]any{"stepId": stepID, "toolName": name, "state": state, "errorCode": code}
					trace.mu.Lock()
					if intent, ok := trace.intents[stepID]; ok && trace.digests[stepID] == argsDigest {
						step["intent"] = intent
					}
					trace.mu.Unlock()
					if len(raw) > 0 && name != "get_assistant_context" {
						step["result"] = json.RawMessage(raw)
					}
					steps = append(steps, step)
				}
				rows.Close()
				receipts = append(receipts, map[string]any{"kind": target.kind, "canonicalId": id, "turnId": turn.TurnID, "jobId": turn.JobID, "state": turn.State, "answer": json.RawMessage(turn.Answer), "metricRead": metricRead, "logRead": logRead, "steps": steps, "failedTools": failed, "frozenWindow": rc.TimeRange})
				if err != nil || (turn.State != "completed" && turn.State != "partial") || len(failed) > 0 || !metricRead || (target.kind == "Pod" && index == 0 && !logRead) {
					t.Fatalf("actual %s investigation: state=%s metric=%v logs=%v failed=%v err=%v", target.kind, turn.State, metricRead, logRead, failed, err)
				}
				job, err := repo.Jobs.Get(requestCtx, b.TenantID, turn.JobID)
				if err != nil || job.Assistant == nil || job.Assistant.AuthorizationSource != "native" || job.Assistant.AuthorizationUserID != account.userID {
					t.Fatal("actual fault did not use persisted native authority", err)
				}
				parent = &turn.TurnID
			}
		}
		var after int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM incident.records WHERE tenant_id=$1`, b.TenantID).Scan(&after); err != nil || after != before {
			t.Fatal("read-only investigation changed incidents", err)
		}
		t.Log("actual Pod restart and Node NotReady: four native model turns with real metrics and Pod logs; historical gaps remain explicit")
	})
}
