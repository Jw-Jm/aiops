# 调查来源与只读授权闭环验收

日期：2026-11-27，ARM64。本批**来源读取与授权机制通过隔离验收**；冻结五例回答质量仍为 **FAIL（2/5）**，不代表正式模型准入、当前发布包部署或全部助手功能通过。

## 实际完成

- 调查执行端连接生产来源 Worker，经过原生账号/会话、数据库持久任务权限、mTLS、签名范围及集群 Lease 校验取得图与来源能力。每个运营评测作业断言冻结的授权来源为 native，用户 ID 和授权版本与实际账号一致。
- 缺少来源传输配置返回未就绪，不再冒充权限拒绝；上下文给出稳定的 `sourceCapabilityFailureCode`，区分禁止、未配置、超时、图未就绪及来源资格失效。失败或能力空列表不能解释为业务数量零。
- 固定取证链同时识别 `qualification_configured` 与 `continuous_verified`。模型可用时间窗口只取请求与资格覆盖的交集，趋势/对比预留前置观测；不会升级来源资格或扩大冻结时间范围。
- 没有冻结故障窗口时，不向模型提供需要该窗口的历史、变更及故障链评估工具；可选窗口参数也只展示实际存在的角色。服务端继续检查全部请求。
- 图列表显式选择授权外 namespace 或无权限的集群级资源时返回 `FORBIDDEN`，避免返回带零数量的成功空列表。授权内确实无匹配数据仍可以返回空列表。

## 真实环境证据

[真实取证及追问回执](actual-model-read.json)和[真实来源标识](actual-source.json)：使用本机 OrbStack API，在临时命名空间创建 Service，按 API 实际分配的 UID 采集；模型两轮均通过签名工具取得同一 Service 的当前快照，精确引用同一 canonicalId，回答 `partial=false`。不改动既有工作负载，不安装新组件。该样本证明真实来源读取及追问，不能外推为真实故障根因或全资源类型验收。

[七项授权矩阵](authorization-matrix.json)：权限内 namespace 为 200；授权外 namespace、外租户、冒用主体、缺失原生会话、撤销角色后均为 403；来源撤下后为 503。拒绝不能返回资源内容或成功的空集合。测试账号没有旧式 role binding，不能借旧权限通过。

[五项既有原生权限与 Lease 回归](native-authority.log)：签名上下文与步骤持久化、已签上下文撤权和取消拒绝、查询结果下钻范围、无浏览器会话的持久作业权限、真实 OrbStack ServiceAccount 的 Lease GET/PUT CAS 均通过。其中签名上下文测试的 Transit 是既有协议夹具；真实模型运行链使用实际 OpenBao Transit，不能混称两份证明。

[运行日志](runtime.log)、[运行回执](runtime.json)、[汇总](summary.json)：Go API/Worker、原生 Python/HolmesGPT、MCP、PostgreSQL、OpenBao Transit 与 VictoriaMetrics/VictoriaLogs 为实际运行服务，外部调用为 DeepSeek。Kubernetes 五例业务对象是明确的协议夹具；指标/日志是导入真实存储的受控数据，归档 S3 为协议夹具。另行执行的 Service 双轮证明才使用真实 OrbStack API/对象 UID。测试网关只转发固定模型上游，临时凭据封存在 Transit；不构成客户正式 v2 模型准入。

## 原评分器结果及未通过边界

[五例原始观测](observations.jsonl)、[评分报告](quality-report.json)、[待填写人工复核表](human-review-template.json)。原 suite、题目、golden 和评分器未修改；五例全部运行结束，问数/澄清两例通过，三例调查或追问因为历史覆盖不完整、部分来源读取失败而保留 `partial`，质量仍 FAIL。人工复核未由智能体代填。

真实当前快照可读取，不表示故障时间窗口内已存在连续历史。缺少 kubelet 日志、网络采样或可信传播边时继续明确未知；不会补造因果关系、将无观测当健康，或删除 partial 使评分通过。五例前后 Incident 数量均未改变。

## 验证与清理

- Python 相关测试 59 项通过，见 [日志](python-tests.log)。Go API/app/analytics/assistant/investigation 与 MCP/tools race 检查通过，见 [日志](service-race.log)；[首次扩大检查](go-race-initial-scale-timeout.log)中的 graph 20K 性能规模测试超过默认 10 分钟，保留超时失败。其他 graph race 测试独立通过，见 [日志](graph-race.log)，不宣称该规模测试通过。
- 合同检查、页面计划校验、总账生成与一致性检查以及 Git 空白检查见本目录对应日志。
- [清理复核](cleanup.json)确认所有本批带标签的临时容器、Kubernetes namespace、ClusterRole/ClusterRoleBinding 已清除；没有改动正式环境或重建签名发布包。最初的编译、原生会话/数据库角色、显式 namespace 空成功等失败均保留在子目录，不能当作当前成功证据。
- AMD64 原生验收仍延期；Node/PVC 真实故障、多源历史连续覆盖、人工中文质量及正式制品交付仍需各自验收。页面其余切片状态不因本批机制测试自动提升。
