# 历史证据完整性与严格五例复测（2026-11-27）

本目录记录：在 12 分钟合格历史窗口下复测冻结五例（`zh-assistant-five-20261013/v1`，摘要 `760cea21…`），以及支撑它的历史覆盖证明机制与权限边界测试。运行入口为 [model-live-20261127/run-runtime.py](../model-live-20261127/run-runtime.py)（`--fault-evidence --history-integrity`）；付费 DeepSeek 调用、真实 kind 故障集群与一次性存储均在进程内编排，结束即清理。

## 机制事实（已独立验证）

- [database-final.log](database-final.log)：`TestResourceHistoryCoverageDatabaseAndRoles` Pod/Node 全通过——连续覆盖判 `complete`；插入断连记录后同一窗口判 `partial`（缺口不被隐藏）；另一租户事务计数为 0（跨租户隔离）；worker 角色回填 `history_recording_origins` 被 SQL 42501 拒绝（起点不可回填）；来源停用后读取失败（撤销即不可用）；`Events[0].EventAt` 精确等于原生 `lastTimestamp`（窗口起点前 1 分钟），证明原生事件时间未被观察窗口吞并。
- 修复过程中的失败记录保留：[database-initial-build-failure.log](database-initial-build-failure.log)、[database-pod-only-passed.log](database-pod-only-passed.log)、[database-node-fixture-failure.log](database-node-fixture-failure.log)（Node 夹具曾返回 `INVALID_INVESTIGATION`，修复后通过）。
- [go-race.log](go-race.log)：`internal/investigation` 等包 `-race` 单元通过（`observed_at` 窗口修改后）。

## 两条边界（已写入工具结果与本验收记录）

1. **覆盖时钟是 `observed_at`**：历史覆盖证明只担保「接收并持久化」的观察时间连续性。工具结果固定携带 `CoverageClock: "observed_at"` 与 `NativeEventTimeCoverage: "native_occurrence_time_not_attested"`；Kubernetes 原生事件发生时间原样保留在 `Events[].EventAt`，不得用接收时间冒充事件发生时间。
2. **关系身份无 UID 证明保留 `partial`**：`RelationsComplete` 要求窗口内每条基线/记录都携带 `relationsComplete` 投影证明；缺失时追加 `historical_relation_identity_unverified` 且不判 `complete`。人工意见不能覆盖该缺口。

## CRL 失败史与修复（生产 5 分钟新鲜度校验全程保留）

- [attempt-01-crl-stale](attempt-01-crl-stale/)：12分钟窗口后采集实例切换，新实例 TLS 被正确拒绝（CRL 超 5 分钟未刷新），`history source did not requalify after collector handoff`。
- [attempt-02-crl-stale](attempt-02-crl-stale/)：SP04 夹具 CA 改为每分钟重签发并原子替换后，切换重合格（epoch 1→2，phase=qualified），但 SP06 调查链路的 CRL 仍过期，模型 dispatch 失败。
- [attempt-03-investigator-crl-stale](attempt-03-investigator-crl-stale/)：同根因定位于 `refreshAssistantFixtureCRL` 仅在 `OPS_ASSISTANT_RUNTIME_ACCEPTANCE=1` 时启动，而五例在 FAULT_EVIDENCE 模式下将其置 0——12 分钟窗口耗尽 5 分钟新鲜度后 zh-001…004 全部 `INVESTIGATOR_FAILURE`（未产生模型调用）；`TestAssistantActualFaultEvidence` 因自带新夹具且仅 83 秒而通过。修复：刷新条件扩展到 evaluation 长路径。
- 三次失败均为测试发布器缺陷，安全校验未放宽：过期 CRL 一律拒绝连接。

## CRL 修复后的两轮补充记录

- [attempt-04-node-followup-unbound](attempt-04-node-followup-unbound/)：五例评测测试整体通过（零工具失败，`docs/evidence/five-case` 输出已随归档移入），但实际故障证据的 Node 追问轮失败——模型未在工具调用中携带 `canonicalId` 时，查询按会话绑定作用域（`Create` 持久化经 `RestrictScope` 已丢失 ResourceContext 的资源锚点）执行集群级聚合，Ready 的 control-plane 被计入得 1，与绑定 Node 的已知零混淆。修复：冻结资源调查中 metrics/logs 查询未指定目标时默认收窄到绑定资源锚点（`internal/httpapi/assistant_tools.go`）。
- [attempt-05-transient-timeout-502](attempt-05-transient-timeout-502/)：两处瞬态故障——12 分钟窗口第 6 分钟 Victoria 指标导入 `context deadline exceeded`；实际故障证据的模型调用遇 DeepSeek 上游 502。均与本批代码修改无关，保留失败记录后重试。
- [attempt-06-upstream-502](attempt-06-upstream-502/)：窗口完整合格（epoch 1→2），但 DeepSeek 上游持续 502，zh-001…004 全部 `MODEL_FAILURE`（无模型输出，失败如实持久化；zh-005 澄清路径无模型调用正常）。探测上游恢复（未认证探测返回 401，服务在线）后重试。attempt-04 的五例有效结果不受影响。

## 实际采集与故障

[live-source/](live-source/) 为 kind 集群 `ops-evidence-708e59`（独立 kubeconfig，未触碰用户 orbstack 上下文）上的真实采集：74 周期、零错误、真实 Pod exit 17 重启与 Node NotReady（`docker pause`）。复测轮次经 UID 核对后复用该不可变采集并回放，不冒充新采集。

## 复测结果（最终，attempt-08，2026-11-29）

- [attempt-07-docker-stall](attempt-07-docker-stall/)：窗口第 4 分钟（18:39）停滞，与本机 Docker 守护进程无响应一致（`docker version` 亦挂起）；恢复后清除滞留容器重跑。
- **attempt-08（本目录 runtime.log/runtime.json、[../five-case/](../five-case/)、actual-investigations.json）：`integrationExitCode: 0`，两个测试全部通过。**
  - `TestAssistantChineseEvaluation`（820s）：合格 12 分钟窗口（epoch 1→2）+ 采集实例切换重合格 + 真实模型读取与授权矩阵通过。五例有 1 次工具失败：zh-002 的日志查询返回 SOURCE_DEGRADED；测试 PASS 不等于零工具失败。
  - `TestAssistantActualFaultEvidence`（81s）：**绑定锚点修复全链验证通过**——Node 两轮（含追问轮）的 `metrics.node-ready` 均返回绑定节点的已知零（`rows: [{value: 0}]`），不再出现集群级聚合误归因。
- 评分（旧评分器，套件摘要一致）：zh-001/zh-005 机器检查 PASS；zh-002/zh-003/zh-004 保留 `partial`。zh-002 日志读取失败、缺少网络观测；zh-003/004 的历史覆盖检查点证明为 complete，但返回明细因字节上限截断（每轮 35 条窗口记录加 1 条基线、35 条变更），并受授权关系及日志/原生事件时间边界限制。不能把这次 zh-003 的缺口归因为窗口早于采集，也不能把受控五例日志读取失败直接归因于另一路实际 kind worker 的暂停。**机器终态仍为 2/5；2026-11-29 Codex 中文复核要求修正三例答复，尚不可宣称整体验收完成。** 不能用补历史、扩大授权或删除 partial 关闭。
- [human-review-template.json](human-review-template.json) 已重新绑定 attempt-08 观测生成（覆盖此前绑定 attempt-04 的版本）。
- 前置有效轮次 attempt-04（五例与评分）保留于 [attempt-04-node-followup-unbound/](attempt-04-node-followup-unbound/)；瞬态失败轮 attempt-05/06（Victoria 超时、DeepSeek 502）一并保留。

## 用户指定的 Codex 复核（2026-11-29）

用户选择“你复核”，本次完成的是 **智能体复核**，不是外部真人或独立人工签署。见 [agent-review.json](agent-review.json)、[逐项结论](case-review.md) 和 [复算核验](review-verification.json)。三份复核绑定模板相同的 attempt-08 观测摘要，原始答复、原评分器、套件及真人表均保留。

复核结论 **REQUIRES_FIX**：zh-002 把窗口末端 Ready=0 的单点结果扩展为全窗口事实；zh-003 称 40 条变更而实际为 35 条；zh-004 两轮称 41 条观测而实际为 35 条窗口记录加 1 条基线。zh-003/004 还把截断结果中一致的状态扩展为全窗口结论。追问的同一 UID/同一窗口、11 个重启增量为零的指标点、20 条有界日志样例均可核对，但不能因此取消采样和截断边界。

后续先修复答复的数字及时间断言，并验证历史结果截断后的表达；不要先把总账改成通过或提交整个累积工作区。本次只核查现有证据并更新复核/台账，没有重建环境、发起付费复测、部署或提交 Git。原真人表仍空，旧严格评分器的 humanReviewPending 仍有三例；用户指定的智能体复核已完成且未通过，不把这两种状态混写。

## 三项答复修复闭合（2026-11-29）

后续已修复上述数量和时间断言问题，见 [答复边界修复](../answer-boundaries-fix-20261129/README.md) 与 [修复复核](../answer-boundaries-fix-20261129/agent-review.json)。服务端按真实回执生成高风险诊断摘要，136 项 Python、Go race、合同及四轮记录候选的生产标准化核验通过。原 attempt-08 答复/REQUIRES_FIX 复核仍作为历史事实保留；没有把原评分或原答复改写成通过。未重新运行五例 live，严格评分仍为 2/5，独立人工签署状态不变。
