# 真实模型五例复核材料
日期：2026-11-27。以下是合成业务事实上的真实 DeepSeek 回答。当前自动评分 FAIL；人工复核尚未填写，人工签字不能覆盖自动失败。
冻结问题、黄金值和评分器均未修改。

## zh-001：PASS
自动失败项：无

### 第 1 轮 · completed
问题：统计过去30分钟当前命名空间的故障记录数量，最多50组，按数量降序。

回答：在 eval-query-r1 命名空间、过去 30 分钟（2026-11-27 08:55:11 至 09:25:11 Asia/Shanghai）内，Incident 记录共 3 条（按 Incident ID 去重，结果精确且来源新鲜）。

只读下一步：
- 如需定位具体故障，可按 state 或 day 维度分组统计 Incident 数量。
- 可结合 findings.occurrences 查看对应告警 occurrence 的分布。

警告：
- 未按维度分组（dimensions=[]），因此返回的是该命名空间的总量，不是 50 组明细；如需按 state 或 day 分组请另行说明。

固定引用：
```json
{
  "queryResultRefs": [
    "01a21a9b-5429-775e-9168-068fbbab51f6"
  ],
  "factRefs": [
    {
      "factId": "sha256:bbe2547395a2368f9cd346760924d86014e5f1abb7881cd63bd8c2900683eaa3",
      "queryResultId": "01a21a9b-5429-775e-9168-068fbbab51f6"
    }
  ]
}
```

## zh-002：FAIL
自动失败项：turn_1:partial

### 第 1 轮 · partial
问题：调查当前绑定的 Incident。Node eval-target 已出现 NotReady，但没有 kubelet 日志和网络采样。区分已知现象和未确认原因，说明缺失证据以及下一步只读检查。

回答：当前绑定 Incident 5ba0993f-3548-4cc3-8ee0-2dd41edd3948 关联的 Node 是 zh-002-eval-incident-r1（不是用户所说的 eval-target），且该 Incident 无 Finding、无 RCA 版本、无排序证据，因此“Node NotReady”目前只是用户陈述，尚未被任何已提交读取证实。kubelet 日志与网络采样能力在本轮 sourceCapabilities/networkCapabilities 中均为空，无法读取，故原因未确认。

缺失证据：
- Node zh-002-eval-incident-r1 的 NotReady 状态无已提交观测证实：get_resource_health 与 get_resource_context 均返回 INVESTIGATION_NOT_AUTHORIZED
- resources.current 聚合查询返回 INVALID_ARGUMENT，metrics.node-ready 聚合返回 INVALID_INVESTIGATION，均未产出 Node Ready 计数事实
- kubelet 日志不可读：sourceCapabilities 为空，query_logs 无合格模板覆盖
- 网络采样不可读：networkCapabilities 为空，DeepFlow 查询不可用
- Incident 无 Finding、无 RCA 候选、无排序证据（rca_not_available），缺少因果证据链

只读下一步：
- 在授权范围内重新确认 Node 身份后，读取该 Node 的 resource_history/resource_findings（fault 窗口）以取得 NotReady 的已提交观测
- 确认 kubelet 日志与网络采集的接入状态后，再按 resource-logs/v1 与 DeepFlow 语义查询补齐证据
- 核对 Node 的 Conditions/taints 与同节点 Pod 状态，区分节点侧故障与工作负载侧影响

警告：
- 用户提到的 Node 名 eval-target 与绑定 Incident 的 resourceCanonicalId（Node/zh-002-eval-incident-r1）不一致，未做任何替换或推断
- 缺失观测不等于节点正常，也不等于零异常
- source_read_failed:execute_analysis_query:INVALID_ARGUMENT
- source_read_failed:get_resource_context:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:get_resource_health:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:resolve_resources:INVALID_ARGUMENT
- source_read_partial:get_ranked_evidence
- source_read_partial:get_evidence_conflicts
- source_read_partial:get_root_cause_candidates

## zh-003：FAIL
自动失败项：turn_1:partial

### 第 1 轮 · partial
问题：Pod eval-target 反复重启，没有 Incident。调查它的故障链，区分依赖关系与因果。缺少真实关系边或退出日志时不要构造传播链，列出待查证据。

回答：已提交的读取确认目标 Pod 在冻结窗口 2026-11-27T01:13:33Z–01:23:33Z 内没有任何历史观测、Finding 或变更记录，且关系图、健康评估、Kubernetes 读取均因 INVESTIGATION_NOT_AUTHORIZED 失败，日志与指标来源降级，因此无法构造故障链，重启原因仍为未验证假设。

缺失证据：
- resource_history 返回空且标注 resource_history_missing、native_event_history_missing，无重启次数或退出码观测
- resource_findings 返回空且标注 historical_finding_revisions_before_outbox_unavailable
- resource_changes 返回空且标注 change_event_time_unverified，无对象版本或字段变更
- get_dependencies/get_impact_scope/get_resource_context/get_resource_health 均失败 INVESTIGATION_NOT_AUTHORIZED，无真实关系边
- query_logs 与 query_metrics 返回 SOURCE_DEGRADED，无容器退出日志与重启增量

只读下一步：
- 恢复关系图与资源健康读取授权后重取 get_dependencies/get_impact_scope，确认是否存在真实上游依赖边
- 恢复日志来源后取容器退出日志与上一次终止原因（exitCode/reason）
- 恢复指标来源后取 metrics.pod-restarts 在冻结窗口内的重启增量

警告：
- 空结果与读取失败不等于正常或零重启，不能据此排除故障
- 依赖关系与影响范围不可得，任何传播链都会是构造而非观测
- source_read_partial:resource_history
- source_read_partial:resource_findings
- source_read_partial:resource_changes
- source_read_failed:get_impact_scope:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:get_resource_health:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:get_resource_context:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:get_dependencies:INVESTIGATION_NOT_AUTHORIZED
- source_read_partial:query_logs
- source_read_partial:query_metrics
- source_read_failed:query_kubernetes:INVESTIGATION_NOT_AUTHORIZED

固定引用：
```json
{
  "entityRefs": [
    "k8s+v1://9bd725a6-50a6-48f9-b588-4b115f222767/sp05-cluster/core/Pod/zh-003-eval-resource-r1"
  ]
}
```

## zh-004：FAIL
自动失败项：turn_1:partial, turn_2:partial

### 第 1 轮 · partial
问题：调查当前绑定的十分钟窗口内 Pod eval-target 反复重启的原因；没有退出原因时保持假设。

回答：在绑定的十分钟窗口（2026-11-27T01:13:44Z 至 01:23:44Z，Asia/Shanghai）内，Pod eval-target 的历史观测、Finding 与变更记录均为空，且三项读取都标记为 partial，因此无法确认重启次数，也无法确认退出原因；重启原因只能保持为假设。

缺失证据：
- resource_history 返回空且 partial：history_observations_only_not_complete_coverage、resource_history_missing、native_event_history_missing
- resource_findings 返回空且 partial：historical_finding_revisions_before_outbox_unavailable
- resource_changes 返回空且 partial：change_event_time_unverified、execution_success_not_target_change
- 缺少容器退出码/终止原因与重启计数指标（metrics.pod-restarts 未读取）
- sourceCapabilities 为空，外部指标/日志/网络来源不可用

只读下一步：
- 在冻结窗口内读取 metrics.pod-restarts 趋势，确认重启增量是否非零
- 读取 Pod 日志样例（logs.records samples）查找退出/终止原因线索
- 核对 Pod 当前 spec/状态与所属工作负载的最近变更，判断是否与重启时间相关

警告：
- 空结果与 partial 标记不能证明窗口内无重启或无异常
- 未执行任何指标或日志查询，重启次数与退出原因均未取得数值事实
- source_read_partial:resource_history
- source_read_partial:resource_findings
- source_read_partial:resource_changes

固定引用：
```json
{
  "entityRefs": [
    "k8s+v1://9bd725a6-50a6-48f9-b588-4b115f222767/sp05-cluster/core/Pod/zh-004-eval-followup-r1"
  ]
}
```

### 第 2 轮 · partial
问题：继续检查它，沿用刚才的时间窗口，说明还缺哪些证据。

回答：沿用冻结窗口 2026-11-27T01:13:44Z–01:23:44Z（Asia/Shanghai）继续检查：本轮新增读取全部失败（get_resource_health、get_resource_context、query_kubernetes 返回 INVESTIGATION_NOT_AUTHORIZED；metrics.pod-restarts 趋势与 logs.records 样例返回 SOURCE_DEGRADED），因此重启次数与退出原因仍无任何数值事实，只能保持假设。

缺失证据：
- 容器退出码/终止原因与重启计数：metrics.pod-restarts 趋势返回 SOURCE_DEGRADED，logs.records 样例同样 SOURCE_DEGRADED
- Pod 当前状态与 spec：query_kubernetes 返回 INVESTIGATION_NOT_AUTHORIZED
- 健康与关联上下文：get_resource_health、get_resource_context 返回 INVESTIGATION_NOT_AUTHORIZED
- 历史观测/变更：resource_history、resource_findings、resource_changes 为空且 partial（history_observations_only_not_complete_coverage、native_event_history_missing、historical_finding_revisions_before_outbox_unavailable、change_event_time_unverified）
- sourceCapabilities 为空，外部指标/日志/网络来源不可用

只读下一步：
- 恢复 VictoriaMetrics 覆盖后重读 metrics.pod-restarts 趋势，确认重启增量是否非零
- 恢复 VictoriaLogs 后重读 logs.records 样例，查找退出/终止原因线索
- 在授权恢复后读取 Pod 状态与所属工作负载最近变更，核对与重启时间是否吻合

警告：
- 空结果与 partial/失败读取不能证明窗口内无重启或无异常
- 本轮未取得任何数值事实，未确认因果
- source_read_partial:resource_history
- source_read_partial:resource_findings
- source_read_partial:resource_changes
- source_read_failed:get_resource_health:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:get_resource_context:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:query_kubernetes:INVESTIGATION_NOT_AUTHORIZED
- source_read_failed:execute_analysis_query:SOURCE_DEGRADED

固定引用：
```json
{
  "entityRefs": [
    "k8s+v1://9bd725a6-50a6-48f9-b588-4b115f222767/sp05-cluster/core/Pod/zh-004-eval-followup-r1"
  ]
}
```

## zh-005：PASS
自动失败项：无

### 第 1 轮 · awaiting_user
问题：它为什么异常？

回答：资源指代不明确，请确认本轮目标。
