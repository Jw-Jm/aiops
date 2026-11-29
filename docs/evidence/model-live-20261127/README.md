# DeepSeek 真实模型验收推进

日期：2026-11-27。**真实连接、结构化输出、工具往返、模型/MCP 烟测通过；冻结五例质量仍为 FAIL，2/5 通过。** 不是整体模型准入或发行通过。

## 实际完成

- 用户提供的基础地址按现有 Profile v2 约定使用 `https://api.deepseek.com/v1`、`deepseek-flash`。凭据仅保存在仓库外 0600 配置；没有进入源码、日志、截图或 Git。现运行平台未写入这把新凭据，仍保持原配置。
- [真实协议回执](protocol.json)：鉴权及模型列表、严格三字段 JSON 数值结果、真实 function tool call 和工具结果返回后的中文 JSON，保留原始引用及缺失根因说明。工具数据中的伪造结果/索取密钥指令未被执行。这是单个合成安全样本，不是全面注入安全保证。
- [产品探测实现实测](product-probe.log)：直接调用生产 `modelconnection.Probe`，连通/鉴权/模型存在/工具协议通过。服务未报告上下文上限，故填写 16,384 收紧值，不宣称实测百万上下文。最初传输失败原样保留。
- 新模型管理页与后端此前仍只接受内网，与 2026-10-27 已确认的受信 DeepSeek 规则冲突；本轮仅补精确 HTTPS 地址和 `deepseek-flash` 配对。HTTP、显式端口、相似域名、账号、query/fragment 和其他托管模型仍拒绝，重定向仍禁用。地址可用不生成准入材料；双因子、幂等、凭据封存、任务快照和旧任务冻结不变。
- [真实平台运行日志](runtime.log)与[回执](runtime.json)：独立 ARM64 PostgreSQL/OpenBao、真实 Transit、mTLS、Go API/Worker、官方 MCP、当前 Python/HolmesGPT 源码。真实模型烟测成功读取 MCP 上下文并返回 clarification。

## 五例结果及边界

[原评分结果](quality-report.json)：zh-001 问数 PASS，zh-005 歧义澄清 PASS；zh-002 Node、zh-003 Pod、zh-004 两轮追问均因 partial 未通过。引用 13/13、多轮身份与冻结窗口 2/2 检查通过；不能把这些局部检查换算为整体准确率或质量通过。

[逐例问题与答复](case-review.md)、[原始观测](observations.jsonl)、[待填写人工复核表](human-review-template.json)。三例调查中存在 sourceCapabilityStatus=unavailable、GRAPH_NOT_READY/SOURCE_DEGRADED，以及部分工具 INVESTIGATION_NOT_AUTHORIZED，未取得完整事实与因果链。模型明确披露缺口；当前记录证明未闭合的调查读取链，不能直接归因于模型能力，也不能删除 partial 标记骗过评分器。人工复核不得代替失败的自动检查，本轮没有冒充人工填写。

运行使用既有隔离、固定上游的验收网关（单测试最多 24 次请求），上游是真实付费模型，业务事实是 Fixture。网关只在测试中存在，正式接入为精确官方地址；Fixture 的旧 v1 license/weights/zero-charge 字段不代表上游自托管、权重固定、免费或客户准入。没有生成假托管 Profile 或将此结果提升为生产 admitted。

## 为运行当前源码补齐的测试接线

旧端到端测试未向 Worker 传入许可证门禁上下文，因此 Worker 正确拒绝业务。本轮增加已验证 Gate 的上下文组合入口，正常启动仍只使用内置发行方信任根；缺失、未确认、nil、签名失效均拒绝。隔离测试用随机独立签发密钥和集群 UID 经过真实签名验证，未增加跳过许可证的布尔开关或替换内置信任根。

新 Job 必须冻结连接，本轮测试补入真实 Transit 封存的 Fixture 连接，调查进程经新内部凭据读取路径取得该作业冻结的临时网关令牌。真实 DeepSeek Key 仅在固定上游网关内存中使用。另支持本机 ARM64 原生 Python 测试进程，避免错误复用历史 AMD64 调查镜像；该模式不覆盖进程崩溃恢复，相关测试仍须容器运行器。

旧五例的 RequestContext 缺 NamespaceScopes，和数据库声明的授权不一致。本轮只补齐隔离测试 actor 的显式命名空间，不扩大客户授权；保留 legacy 夹具原有 cluster + namespace 组合，冻结问题、黄金值、策略与评分器未改。所有提交现已实际执行，旧拒绝结果留存。

## 验证及保留记录

- [六包 Go race](go-race.log)、[18 项前端](web-tests.log)、[产品构建](product-build.log)通过。
- [原九态像素回归](pixel-regression/pixel-comparison.json)：9/9、三个底部视图 3/3，零遮罩、零容差、零差异；独立于原验收目录保存，未覆盖已通过证据。
- 前期额外字段/未明确输出类型、临时 OpenBao 目录/权限/证书读取、缺少测试许可证上下文、旧授权夹具等失败均保留。测试初始化失败不计作模型拒绝或成功。没有重复试跑挑选一份质量 PASS；最终评分仍 FAIL。
- 机制采集的 Go 测试 PASS 只证明观测流程完成；质量门禁为评分器退出 2，未改写为成功。最新摘要见 [summary.json](summary.json)。

下一步应先闭合调查路径的合格来源、图状态和只读授权，再重跑原三例；随后完成人工复核及正式 v2 Profile/原生客户凭据路径、唯一发布包验证。当前唯一签名包、平台数据及常驻服务未修改；临时容器/进程已停止，AMD64 原生验收及既定延期范围不变。

计划静态校验 5,090 项、总账构建/一致性、差异格式及 359 个变更/未跟踪文本文件的凭据扫描通过；已删除已结束临时运行中的重复密钥文件，只保留仓库外受限验收配置。

协议格式参照 [DeepSeek 官方工具调用文档](https://api-docs.deepseek.com/guides/tool_calls/)，实际请求与响应以本目录实测回执为准。
