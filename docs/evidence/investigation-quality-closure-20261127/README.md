# 调查证据覆盖与回答质量推进

2026-11-27，ARM64。**可避免的查询错误已修复，真实故障取证与追问单独验证；原五例严格质量门禁仍不得宣称通过。** 本批不修改原题、golden、评分器、人工评分或既有失败证据。

## 工程修复

- 来源选择区分非法查询与缺少合格来源。趋势点数不合法返回 `INVALID_ARGUMENT`，不会再伪装成来源故障；只有唯一合格适配器才能执行。
- 查询提示继承已冻结的请求/资源故障窗口，按照资格覆盖、有效期、前置观测、步长及包含两个端点的结果点数计算；无用户窗口时单独标记来源观测窗口。不产生未来观测，不更改用户明确指定的端点或步长。字段和分组遵循真实目录。
- 调查先经原 MCP/台账读取当前资源快照，再读历史。Incident 目标只取已经提交的 Incident 记录。历史为空不能否定当前确实观察到的重启次数/退出码；当前快照也不能回填成早期历史。
- 修复已观测零值被丢失的问题：Node Ready 和 Pod phase 聚合使用布尔比较保留实际存在的零值序列；没有序列仍是无数据，没有添加全局 `vector(0)`。真实 NotReady Node 的 Ready 计数必须是已观测的 0。
- Node 指标及能力按集群和精确 Node UID 校验，不再混入无关命名空间；纯命名空间授权仍不能读取 Node。Pod 范围仍逐 namespace 检查。
- 采集器只接受带时区且不在未来的日志时间戳，支持带 UID/重启次数复核的 previous 日志读取。`unable to retrieve container logs` 等传输文本记录为日志缺口，不送入日志存储充当应用事实。

## 真实故障与原始证据

[实际采集回执](actual-fault/live-source/receipt.json)、[原始观测](actual-fault/live-source/observations.jsonl)、[受控故障设置](actual-fault/actual-fault-setup.json)。使用临时独立 kind 双节点集群，未中断现有 OrbStack 平台。Pod 实际执行退出 17，另一稳定 Pod 提供对照和实际 cAdvisor 观测；暂停仅属于本批的 worker 容器，由真实控制面将该 Node 的 Ready 条件标为 Unknown / NodeStatusUnknown。

共采集 74 轮、1,190 条指标样本及 88 条日志，无采集错误；4 次日志不可取得被保留为缺口。日志仅准入有界样例，不准入完整计数或完整覆盖。NotReady 是控制面的实际观测；不能由此单独断定硬件宕机、网络故障或 kubelet 的具体根因。

[四轮实际调查](actual-fault/actual-investigations.json)记录 Pod/Node 首轮及追问、真实指标/日志读取、原生作业授权、精确 canonicalId、冻结窗口和引用。追问使用同一 UID 和时间范围。原始样本经摘要和当前对象 UID 复核后可重放到临时 Victoria 存储，见 [重放声明](actual-fault/replayed-source.json)；原始事件时间不变，重放不冒充新采集或当前连续覆盖。归档 S3 仍是明确的协议夹具，不构成生产存储准入。

## 五例质量边界

[原五例观测](five-case/observations.jsonl)、[严格评分](five-case/quality-report.json)、[逐例复核材料](five-case/case-review.md)、[待填写人工表](five-case/human-review-template.json)。suite SHA256 仍为 `760cea21e3152c34474e75f5069339607ba4c548578b9628dad9b717c7b1c777`。

修复目标是消除可以避免的取证失败、正确区分已观测零和无观测、使用真实对象并保持追问范围。历史窗口、关系或日志覆盖不完整时继续保留 `partial`。尤其现有历史工具没有完整历史覆盖证明，日志 samples 本身也不代表完整日志；服务端会保留这些限制，人工意见不能覆盖失败的自动门禁。

因此本批不是原五例 5/5 通过，也不是根因已确认。[剩余质量门禁](remaining-quality-gates.md)逐项记录原因。完整历史覆盖、适用关系/故障链、人工中文质量和正式模型准入须各自取得证明；不能靠补写历史、扩大授权、删除 partial 或替换评分器来关闭。

## 检查及环境

最终原五例与真实四轮的失败工具调用均为 0；真实 Node 两轮 completed、Pod 两轮 partial。相关 Go race 通过，Python 64 项、采集器 3 项及合同/计划/总账检查通过，见本目录日志和 [汇总](summary.json)。最初镜像导出、日志传输文本、Node 资格及测试编排失败保留在子目录。[清理回执](cleanup.json)确认临时服务、kind 集群、新增节点镜像及私有 kubeconfig 均已删除，用户上下文仍为 OrbStack。

没有部署正式环境、重建唯一发布包、提交/推送 Git 或恢复 KubeVirt/CDI、Trace、PyRCA、生产 HA；AMD64 原生验收仍延期。
