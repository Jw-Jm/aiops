# 原五例逐例复核材料

原题、golden 和评分器保持不变。工具无失败不等于覆盖完整；人工复核不能替代未通过的自动门禁。

## zh-001

第 1 轮：`completed`，`partial=false`。

在 eval-query-r1 命名空间、过去 30 分钟（2026-11-27 13:45:18 至 14:15:18 Asia/Shanghai）内，Incident 记录总数为 3 条。用户未指定分组维度，因此按总量返回，未做分组。

缺失证据：

警告：该计数来自控制面快照，为零或非零均不能推断物理环境是否存在故障。

工具：get_assistant_context(succeeded)、describe_analysis_dataset(succeeded)、execute_analysis_query(succeeded)

## zh-002

第 1 轮：`partial`，`partial=true`。

已确认现象：绑定 Incident 57b9da06-bc70-412b-88dd-1762b828eb43 关联的 Node eval-target（zh-002-eval-incident-r1）当前 Ready=False（reason=ControlledNotReady），health=abnormal，且该 Node 在 05:15:07Z–06:15:06Z 窗口内 Node Ready 计数为 0（exact）。未确认原因：没有 kubelet 日志、没有网络采样，也没有 RCA/ActionPlan 版本，因此 NotReady 的根因仍只是假设。

缺失证据：无 kubelet 日志：logs.records 样例只返回应用层 error（application exited with code 1），不含 kubelet/节点组件日志，无法判断 NotReady 的节点侧原因；无网络采样：networkCapabilities 为空，DeepFlow 未对本冻结范围提供任何合格操作，无法评估丢包/重传/连接失败；无 Node 级硬件与内核证据：未读取 CPU/内存/NIC/磁盘/PSU/BMC 事件与 node-kernel-logs；Incident 无关联 Finding（findings.items 为空），也无 RCA/ActionPlan 正式版本（currentRcaRevision=0）；资源图 relationReferences 为空，无法建立依赖或影响链

警告：logs.records 为 bounded_sanitized_samples_not_total_count：返回 20 条样例仅表示本次样例数，不是日志总数，且样例始终 partial；Node Ready 计数 0 来自完整已验证覆盖窗口，仅代表该窗口内无 Ready 观测，不能推断更早时段状态；source_read_partial:execute_analysis_query；query_result_incomplete

工具：get_assistant_context(succeeded)、get_incident_context(succeeded)、get_formal_references(succeeded)、get_resource_context(succeeded)、describe_analysis_dataset(succeeded)、describe_analysis_dataset(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)

## zh-003

第 1 轮：`partial`，`partial=true`。

当前快照显示 Pod eval-target 处于 CrashLoopBackOff：容器 app 未 Ready，上次终止原因为 Error、exitCode 1，restartCount 为 3，因此重启异常是已观察事实；但依赖图为 0 条边、历史/变更/告警均为空，无法构造故障传播链，只能给出待查证据。

缺失证据：依赖图返回 0 条 relationReferences（scope_limited），缺少真实关系边，无法区分依赖与因果；resource_history 在 06:03:39Z–06:13:39Z 窗口无记录，且标记 resource_history_missing / native_event_history_missing；resource_findings 无历史 Finding 修订（historical_finding_revisions_before_outbox_unavailable）；resource_changes 无变更事件，change_event_time_unverified，执行成功不等于目标变更；缺少容器退出日志/退出原因明细（仅知 lastState terminated reason=Error exitCode=1）

警告：get_resource_context 返回 partial=true 且 warnings 含 scope_limited，依赖关系不完整；当前快照仅证明 2026-11-27T06:15:12.847733Z 时刻的状态，不能回溯证明故障窗口内的情况；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)

## zh-004

第 1 轮：`partial`，`partial=true`。

当前快照显示 Pod eval-target 的容器 app 处于 CrashLoopBackOff、Ready=False、restartCount=3，lastState 为 terminated/Error/exitCode=1，说明窗口内确有反复重启且上一次以退出码 1 结束；但十分钟窗口内的历史观测、Finding 与变更记录均为空，无法确定触发退出的具体原因，只能保持假设。

缺失证据：resource_history 返回空：history_observations_only_not_complete_coverage、resource_history_missing、native_event_history_missing，窗口内无历史观测与原生事件；resource_findings 返回空：historical_finding_revisions_before_outbox_unavailable，窗口内无 Finding 修订；resource_changes 返回空：change_event_time_unverified、execution_success_not_target_change，无法确认窗口内是否有配置或镜像变更；缺少容器退出前的日志与退出原因细节（未读取日志样例，退出码 1 的具体触发点未知）；get_resource_context 标记 partial 且 scope_limited，依赖关系为空，无法判断上游依赖是否参与

警告：当前快照仅证明 2026-11-27T06:15:12Z 采集时刻的状态，不能回溯证明十分钟窗口内每一时刻；历史与变更读数为空不等于窗口内无异常或零重启；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)

第 2 轮：`partial`，`partial=true`。

沿用冻结窗口 2026-11-27T06:03:45Z–06:13:45Z 做了新的只读检查：日志样例显示容器 app 在窗口内每 30 秒出现一次 error 级“application exited with code 1; root cause not established”，与当前快照的 CrashLoopBackOff、restartCount=3、lastState terminated/Error/exitCode=1 一致；但重启增量趋势在全部 11 个时间点均为 0，与快照重启计数存在口径冲突，退出根因仍未确立。

缺失证据：日志样例仅返回 20 条脱敏样例（bounded_sanitized_samples_not_total_count），不是窗口内日志总数，且样例内容未给出退出码 1 的具体触发点；重启增量趋势 11 个点全为 0，与当前快照 restartCount=3 口径冲突，缺少窗口内重启时间点与退出原因事件（resource_history 仍为空：resource_history_missing、native_event_history_missing）；resource_findings 为空：historical_finding_revisions_before_outbox_unavailable，窗口内无 Finding 修订；resource_changes 为空：change_event_time_unverified、execution_success_not_target_change，无法确认窗口内是否有配置/镜像变更；get_resource_context 与 get_resource_health 均标记 partial/scope_limited，依赖关系为空，上游依赖与配置引用未验证

警告：当前快照仅证明 2026-11-27T06:15:12Z 采集时刻状态，不能回溯证明窗口内每一时刻；重启趋势为 0 不等于窗口内无重启，也不与快照 restartCount=3 相互印证；日志样例为有界脱敏样例，value=20 仅表示返回样例数，不是日志总数；source_read_partial:get_resource_context；source_read_partial:resource_history；source_read_partial:resource_findings；source_read_partial:resource_changes；source_read_partial:get_resource_health；source_read_partial:execute_analysis_query；query_result_incomplete

工具：get_assistant_context(succeeded)、get_resource_context(succeeded)、resource_history(succeeded)、resource_findings(succeeded)、resource_changes(succeeded)、get_resource_health(succeeded)、execute_analysis_query(succeeded)、execute_analysis_query(succeeded)

## zh-005

第 1 轮：`awaiting_user`，`partial=false`。

资源指代不明确，请确认本轮目标。

缺失证据：

警告：

工具：

