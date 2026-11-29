# 答复数量与时间范围修复（2026-11-29）

本批修复 [attempt-08 中文复核发现的三项问题](../history-evidence-integrity-20261127/case-review.md)。**源码与记录回放修复通过；没有重新部署或重跑原五例 live 验收。** 原五例机器评分仍为 FAIL（2/5），原始观测、人工表及失败记录均未改写。

## 修复行为

- 外部分析工具结果记录 `queryOperation`；`metrics.node-ready` 的 aggregate 明确标记 `valueTimeBasis=instant_at_window_end`。来源覆盖范围不再被当成数值在整个窗口持续成立的证明。
- 调查器对真实工具回执生成 `returnedCounts`：窗口记录、基线、事件、变更、执行分别计数，明确只是返回条数，不跨工具、轮次累加，也不冒充总数。
- 对绑定资源的截断历史、Ready 单点结果，服务端根据回执生成诊断摘要，在现有 `holmes_adapter.decode` 路径中标准化后再做输出及引用校验。模型原候选不改写；解释、假设及引用保留。摘要约束只作用于 diagnosis，澄清/unsupported 不被改写；另一个资源的历史不能覆盖冻结资源的摘要。
- 明细截断与采集覆盖证明分别保留。完整检查点不能把 35 条返回记录变成完整窗口历史；零增量只支持已返回指标采样点未观测到增长。没有提高上限、扩大权限、回填历史或删除 partial。

zh-002 的新摘要只确认 `2026-11-29T01:10:34Z` 求值点 Ready=0。zh-003 和 zh-004 两轮均明确「35 条窗口历史观测 + 1 条基线，明细已截断」，不再引用 40/41 条记录。

## 验证及失败记录

[Python 全量测试](python-final.log)：136 passed（2 条现有依赖弃用警告）；新增测试覆盖错误数量、单点/全窗口断言、完整检查点但明细截断、冻结锚点、非诊断结果不被改写、原候选不可变，以及实际调查器终结路径无需额外模型请求即可生成正确摘要。[Go race](go-race.log) 的 httpapi/analytics 及 [合同检查](contracts.log) 通过。

[模型回放](replay-answers.json) 使用 DeepSeek 和 attempt-08 固化证据，包含 zh-002/003 各一轮及 zh-004 两轮。它是答复生成回放，未执行 MCP/Job，也没有新采集。旧回执的 queryOperation/valueTimeBasis 根据已记录 QueryIntent 重建，不能冒充已部署新 HTTP 元数据的 live 证明。

- [第一次回放](attempt-01-replay/) 保留 zh-004 首轮 JSON 解析失败；单轮重试所得 [提示词阶段结果](attempt-02-prompt-only/) 虽正确描述截断警告，仍在摘要说“窗口内持续”，因此没有以挑选通过回答代替修复。
- 后续的严格摘要枚举回放有一例把“观测”改写为“观察”而校验失败，原候选保留在 `replay-answers.json`。最终实现由服务端直接生成摘要，避免依赖模型逐字复制，也不为措辞修复增加付费请求。
- [离线核验](verification.log) 将这四轮真实模型候选全部交给相同的生产摘要标准化/校验函数，**4/4 通过，额外模型请求为 0**。见 [最终答复](verified-answers.json)；原候选摘要、对应原观测摘要、其余答复字段与 partial 均保留可核对。
- [Codex 复核](agent-review.json) 逐例关闭本批三项修复。它是智能体复核，不是独立人工签署。

复现：在平台仓库根目录，使用 investigator 虚拟环境及 `PYTHONPATH=services/investigator/src` 执行 `verify-recorded-answers.py` 可离线核验。`replay-recorded-answers.py` 是已保留的模型回放采集脚本，会读取仓库外凭据并发起付费请求；最终标准化验证入口为离线脚本，不需要再调用模型。

未提交 Git、重建唯一发布包、部署环境或恢复 AMD64/KubeVirt/CDI 等延期验收。本批结论不覆盖整个累积工作区，也不声称模型其他自由文本在所有问题上都不会出错。
