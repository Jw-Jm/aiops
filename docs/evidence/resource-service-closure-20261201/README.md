# 资源接入与业务服务归属批次进度

本批目标见 `docs/plans/resource-service-closure-batch-20261201.json`。当前完成业务归属后端源码与隔离机制回归，整批仍在开发。主环境继续运行原已验收的 3c5 包，未部署本批代码、未重建安装包。

业务服务独立于 Kubernetes Service，按稳定 Canonical ID/UID 维护关联，包含名称、环境、责任团队和受限负责人。迁移 81 新增四张租户隔离表；修订快照不可修改，业务行、关联、修订、审计和幂等回执在同一事务提交。仅有平台管理员角色不能获得业务操作权，写入及重放在事务内重证当前原生会话和 operator 范围。成员选择只返回覆盖全部归属范围的有效负责人，不开放账户总目录。部分资源越权的服务整体隐藏。

四个原公共操作 C-083/C-084/C-101/C-126 已声明并接入正式 Foundation；另增加受限成员选择操作。公开 JSON Schema 与 Go/TypeScript 绑定同源生成。解除最后一个关联仍保留服务原来的 namespace 权限边界。停用或收窄来源、已删除资源、已失去资格的负责人分别如实显示 unavailable/retired，不按显示名替换身份。

`business-service-native-http.json` 绑定最终源码及 `business-service-final-race.log`，12 组原生账号 HTTP 处理链（进程内 httptest 请求）/真实隔离 SQL 检查及竞态检查通过：成员范围与双角色隔离、持久创建与精确重放、非法及越权输入/CSRF、修订冲突和不可变历史、并发单一成功、部分服务隐藏、租户 RLS/空成员选择器、同名新 UID 不继承、停用负责人、停用来源、解除最后一个关联保留范围，以及认证后/写事务前撤权阻止提交。未把这些机制测试说成真实来源或产品验收。

失败记录保留：attempt-01 为新测试文件未使用导入导致编译失败；attempt-02 的查询测试没有转义 Canonical ID 内的 `+`，服务器按无效参数拒绝，修正客户端 URL 编码后通过；attempt-03 为原 7 组检查通过，attempt-04 扩展到 11 组，attempt-05 为 12 组及空服务边界；attempt-06 为合同编码声明修正后的重验，最终 `business-service-final-race.log` 又覆盖来源范围收窄，不以旧日志代替新源码。初次测试数据库的 internal 网络未发布 loopback 端口，确认平台表为零后仅删除本批拥有的空容器/空网络/空卷重建，见 `postgres-attempt-01.json`。现测试实例使用独立网络和 loopback 端口，不声称公网出口阻断。测试凭据位于仓库外受限目录，含审计的测试库保留，不绕过保护清理。

代码生成原先用 `go generate ./...` 扫描到本地离线构建模块缓存而中断；`make generate` 改为仓库中实际拥有生成指令的 `api` 与 `internal/persistence` 包，不搬移或删除旧缓存。`check-generated` 继续在 Git 排除规则下隔离重建并比较全部既有生成物。

尚待：SL-124/341/342/343/434 抽屉、编辑、相关故障、登记和校验状态的真实页面、逐态视觉；资源详情及告警/故障归属读取贯通；L04 接入维护全链路缺口；适用通知闭环；统一回归、独立复审、唯一候选包与 ARM64 安装/重启及最后主环境切换。AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备保持延期。没有把 12 组检查外推为 L08 整项完成。

源码检查：`go-unit-contract-final.log` 中业务包、HTTP 包和合同包通过；`check-generated-final.log` 中隔离重生成比对通过；`web-tsc-final.log` 的 TypeScript 检查退出码 0；`migration-roles.log` 的连续性、权限和从迁移 1 升级到 81 检查通过。首次合同门禁因缺少 Canonical ID 查询格式及 allowReserved 声明失败，保留 `go-unit-contract-attempt-01.log`，修复后再验通过。进度校验最初因四操作仍标“拟新增”失败，按实际公共声明更新当前 contracts.csv 后通过，原始计划及旧失败不改写。


## 归属页面及相关故障读取检查点

源码现已接入 `/resources` 的服务归属抽屉、登记/编辑表单和相关故障抽屉，以及资源详情的业务归属摘要。选择器按稳定资源/用户 ID 提交，同名候选附 ID 后缀；修改资源会清空负责人并要求重新核对。未知保存结果锁定内容，使用同一幂等键和正文核对；版本冲突要求显式重读。没有默认推断环境或目标。八组表单状态测试通过，真实 Ant 组件另由浏览器检查覆盖。

告警与故障列表增加 `businessServiceId` 过滤，仅依据当前完整授权服务的稳定资源关联读取；空关联返回零条，部分越权服务返回不可见，分页游标绑定调用者和服务修订。`ownership-integrated-final-race.log` 的 13 组检查通过，新增相关故障精确过滤、翻页、跨用户/旧修订游标拒绝，以及空服务不会扩展读取范围。旧 12 组证据保留原来的源码绑定，不改写为本次结果。

`browser-attempt-02/report.json` 记录真实 Chrome、原生会话、实际 Foundation 和隔离 PostgreSQL 的登记→整页刷新→编辑→已提交响应丢失→同请求重试→相关故障链。SQL 复核最终 revision=2、不可变历史=2、创建/更新审计各1，未重复更新。资源目录元数据为明确的夹具并显示 partial/unknown，所有归属、成员、故障请求均由实际后端处理；无真实采集/TLS部署验收主张。截图仅为运行态证据，原五切片像素比较仍 not_verified。首轮失败由测试脚本在选择后按 Escape 关闭编辑窗引起，脚本改为点击名称字段收起选择器；失败截图、报告和日志保留。

当前检查通过：前端构建及类型检查、8组表单测试、13组真实SQL竞态回归、业务/HTTP/合同包测试与隔离代码生成比对。当前检查点详见 `ownership-ui-checkpoint.json`。L04 来源运行配置维护、逐态像素比较、适用通知、独立复审及统一发布仍未完成；主环境未切换。


## 来源登记与采集观测分离

来源列表新增只读 `collection` 投影，后台页面将“登记状态”与“采集观测”分栏，10 秒重读并展示核对时间、来源修订、核心类型覆盖数。仅当前修订、当前范围摘要、17 个核心 GVR 均有未停止/非 legacy/无错误的连续连接证明，LIST 已完成、心跳与连接探测未过期时，显示核心资源正在观测。缺当前修订为 pending；断连、缺类型、过期为 degraded；停用与不兼容分别呈现。其他来源类型保持 unknown，写入回执 collection=null，必须重读来源列表。没有开放额外查询权限或把空采集当作日志/指标数据存在。

复用既有覆盖事件、租户 RLS 与运行角色；没有新增表、迁移、服务或依赖。读取按每个来源/所需 GVR 使用主键倒序 LIMIT 1，不扫描保留的历史事件。`source-observation-final-race.log` 覆盖真实 SQL/受限 API 角色读取与 Worker 写证明、17 类通过、断连、修订后不继承、停用，另回归历史迁移和登记审计；`source-kubernetes-scope-final.log` 单独回归 Kubernetes 范围规则。`source-unit-contract.log`、`source-web-checks.log`、`source-web-types.log` 记录合同、前端 14 组及类型检查。

这仍是 L04 的局部检查点：运行器仍固定启动时来源修订；凭据验证、只读权限核验及配置变化后的完整重新接入待完成。采集状态组件并未完成浏览器/像素验收，真实外部来源未验。原始 attempt-01 日志保留；随后改为有界索引读取后重跑 final-race。详见 `source-observation-checkpoint.json`。
