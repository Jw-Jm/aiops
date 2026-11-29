# 冻结五例复核材料

原题、golden、评分器均保持不变。工具失败已消除，质量仍 FAIL；人工复核不可覆盖未通过的自动检查。

## zh-001

第 1 轮：`completed`，`partial=false`。

在 eval-query-r1 命名空间、2026-11-27 13:32:59 至 14:02:59（Asia/Shanghai）的过去 30 分钟内，Incident 记录共 3 条（按 Incident ID 去重，结果完整未截断）。

缺失证据：

警告：该计数为授权过滤后的控制面快照，为零或非零均不能推断物理环境不存在故障。

工具：get_assistant_context(succeeded)、describe_analysis_dataset(succeeded)、execute_analysis_query(succeeded)

## zh-002

第 1 轮：`partial`，`partial=true`。

已确认现象：绑定 Incident 1d5396a0-0d66-4b56-8141-a2be6847afdc 关联的 Node eval-target（zh-002-eval-incident-r1）在 2026-11-27T06:02:52Z 快照中 Ready=False、reason=ControlledNotReady、health=abnormal；但 Node Ready 指标在覆盖窗口内返回 no_data，日志样例只显示应用容器退出（exit code 1），未提供 kubelet 或节点级证据，因此 NotReady 的原因仍未确认。

缺失证据：无 kubelet/节点级日志：logs.records 样例仅含应用容器退出记录，未覆盖 kubelet 或 node-kernel 日志模板；无网络采样：networkCapabilities 为空，DeepFlow 未对本冻结范围开放任何网络操作；metrics.node-ready 在 2026-11-27T05:02:48Z–06:02:47Z 返回 no_data（no_observations），无法量化 Ready 状态变化时间点；Incident 无关联 Finding、无 RCA 版本（currentRcaRevision=0）、无正式引用，缺少结构化根因证据；资源图无依赖边（edges=[]），无法判断上游/下游影响链

警告：logs.records samples 为脱敏有界样例（limit=20，truncated=true），value=20 仅表示返回样例数，不是日志总数；Node 快照仅证明 2026-11-27T06:02:52Z 时刻的状态，不能外推到更早故障窗口；no_data 与空网络能力均不能推断正常或零；source_read_partial:execute_analysis_query；query_result_incomplete；query_result_incomplete

工具：get_assistant_context(succeeded)、get_incident_context(succeeded)、get_formal_references(succeeded)、get_resource_context(succeeded)、describe_analysis_dataset(succeeded)、describe_analysis_dataset(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)

## zh-003

第 1 轮：`partial`，`partial=true`。

当前快照显示 Pod eval-target 处于 CrashLoopBackOff：容器 app 未就绪，上次终止原因为 Error、exitCode=1，restartCount=3，因此“反复重启”有直接观测依据；但依赖图中没有任何关系边，历史、变更、Finding 均为空，无法构造传播链，也无法确认根因。

缺失证据：依赖图返回 edgeCount=0、relationReferences 为空（scope_limited），缺少真实关系边，无法区分依赖与因果；resource_history 在 05:51:18Z–06:01:18Z 窗口无记录，且标记 resource_history_missing、native_event_history_missing；resource_changes 无变更事件，change_event_time_unverified；resource_findings 无历史 Finding 修订；缺少容器退出日志/退出原因明细（仅知 reason=Error、exitCode=1）

警告：get_resource_context 返回 partial=true、warnings=[scope_limited]，关系数据不完整；当前快照仅证明 2026-11-27T06:02:54Z 时刻的状态，不能回溯证明故障窗口内的状态；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)

## zh-004

第 1 轮：`partial`，`partial=true`。

当前快照显示 Pod eval-target 的容器 app 处于 CrashLoopBackOff，lastState 为 terminated/Error、exitCode=1、restartCount=3，Ready=False，说明窗口内确实存在反复重启；但十分钟窗口内没有历史观测、Finding 或变更记录，退出原因（日志/事件）尚未取得，因此只能保持假设。

缺失证据：resource_history 在 05:51:24Z–06:01:24Z 窗口返回空，缺少重启时间线与退出原因；resource_findings 无历史 Finding 修订（historical_finding_revisions_before_outbox_unavailable）；resource_changes 无变更事件，change_event_time_unverified；未取得容器日志/退出输出，无法确认 exitCode=1 的根因

警告：get_resource_context 返回 partial=true 且 warnings 含 scope_limited，关系图为单节点无边；当前快照 collectedAt 为 2026-11-27T14:03:26+08:00，仅证明该时刻状态，不能回溯证明窗口内每一时刻；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)

第 2 轮：`partial`，`partial=true`。

沿用 05:51:24Z–06:01:24Z 窗口做了新的只读检查：日志样例显示容器 app 每 30 秒出现一次 error 级“application exited with code 1; root cause not established”，与当前快照的 CrashLoopBackOff/exitCode=1 一致；但重启增量趋势在 11 个时间点均为 0，CPU 趋势全为 0 cores、内存恒为 1024 bytes，说明指标侧未记录到重启或资源压力，退出根因仍无法确认。

缺失证据：日志样例为脱敏有界样例（value=20 仅为返回样例数，非日志总数），且消息本身声明 root cause not established，缺少退出前的应用堆栈/配置或依赖错误；resource_history 在窗口内无观测，缺少重启时间线与原生 Event（native_event_history_missing）；resource_findings 无历史 Finding 修订（historical_finding_revisions_before_outbox_unavailable）；resource_changes 无变更事件，change_event_time_unverified；重启增量趋势全为 0 与当前 restartCount=3 不一致，缺少指标采集口径/UID 标签与重启时刻的对应证据

警告：get_resource_context 返回 partial=true 且 warnings 含 scope_limited，关系图为单节点无边；当前快照 collectedAt 为 2026-11-27T14:03:26+08:00，仅证明该时刻状态，不能回溯证明窗口内每一时刻；logs.records samples 结果 status=partial，bounded_sanitized_samples_not_total_count；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes；source_read_partial:execute_analysis_query；query_result_incomplete

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)

## zh-005

第 1 轮：`awaiting_user`，`partial=false`。

资源指代不明确，请确认本轮目标。

缺失证据：

警告：

工具：

