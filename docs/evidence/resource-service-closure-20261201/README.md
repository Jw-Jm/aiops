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


## 来源运行配置与登记修订衔接

`runtime-rebind-qualified-race.log` 是本次当前源码的主要机制证据。Worker 固定本进程启动时的配置文件路径，每 5 秒核对配置与既有来源登记；只处理部署材料中已有的稳定来源 ID/端点，不发现或接管其他服务。停用来源/集群会移除运行绑定并等待旧 watch 退出；重新启用、范围收窄可在原凭据引用/版本不变且不可变原修订历史可证时采用新修订。范围必须同时落在原历史与部署材料上限内，去掉限制维度或标签、增加 namespace/租户等均不能自动放行。历史缺失、凭据轮换、范围扩展或身份变化保持待配置，不把旧连接复制为新证明。

可信运行材料更新后重新核验绑定并建立新连接，不依赖重新安装平台。服务身份、监听/路由、归档后端及阶段配置保持固定；来源修改不能改变这些服务边界。替换前取消并等待旧采集器退出，关闭其私有 HTTP 连接池；启动失败也清理对应上下文。无效来源配置会禁用来源工作、保持降级，并启用同一进程内不含来源的控制路由，审计/存储证据路径继续保留，不增加服务或 Pod。修复后按固定周期重试。正常停机为可重复调用且有界的关闭过程。

两条真实 Worker 测试通过竞态检查：一个覆盖实际 mTLS 监听/文件更新/边界拒绝/修复及控制路由，审计入口仍拒绝缺少签名的非法请求；另一个覆盖真实租户 SQL、修订与审计写入、17 类采集覆盖记录，以及启停→同凭据恢复→收窄后无 secondary namespace 请求→轮换后停止→显式提供匹配材料后恢复。Kubernetes 的 TLS、Bearer 校验、LIST/WATCH 与 Lease CAS 是明确的协议夹具，空清单不等于有业务数据，不能作为真实集群只读 RBAC 或真实硬件验收。图租约在新采集器重新达到资格前仍可能等待，采集证明不替代图服务可用性验收。

早期记录保留：`runtime-reload-attempt-01.json` 为测试漏配归档数据库池导致 panic，补齐隔离数据库并增加启动输入检查；`runtime-reload-attempt-02.log`、旧 `runtime-reload-final-race.log` 是此前仅文件重载阶段的结果，现由主要证据取代。`registration-rebind-attempt-01/02.log` 超时的根因是夹具 bookmark 缺失类型元数据；曾尝试的空清单类型推测未证明有效，相关产品改动已撤回。`attempt-03` 首次走通，最终主要证据在撤回临时改动后重新通过，不将旧猜测记为产品缺陷。

L04 仍未完成：当前机制不代替凭据验证、声明范围内的只读权限核验、OpenBao 引用与运行材料的实际关联、接入/轮换页面或真实来源验收。未重建包、未部署本批源码、未修改主环境。逐文件源码绑定与后续项见 `runtime-rebind-checkpoint.json`。


本次相关五包（app、Kubernetes、graph、HTTP、source）的竞态单元检查见 `runtime-rebind-unit-scoped-race.log`，均通过。套件选择沿用 Makefile `test-unit` 对容量及 native 测试的明确分离。最初直接按包运行误带 20K 容量测量，确认仍在运行后仅取消本次拥有的该测量进程，保留 `runtime-rebind-unit-race.log` 与 `runtime-rebind-unit-selection.json`，不把容量测量记为通过；随后按仓库既定单元选择重跑通过。没有通过环境变量豁免或修改容量门槛。


## 采集身份与 Worker 执行身份隔离

Worker 同时拥有受控执行权限，不能将其身份整体声称为只读。现在本地采集 Chart 为原有 Worker 配置独立 `ops-collector` 身份：Worker 只用挂载的 kubelet 轮换凭据对固定名字申请 600 秒短期 TokenRequest，采集只使用内存中的受限身份，不增加服务、Pod、长期 Token Secret 或依赖。复用原执行凭据签发代码；缓存串行去重，在有效期 2/3 自动续期，签发/主体/期限不匹配时拒绝，不退回 Worker 或匿名身份。真实 JWT 的主体和到期时间须与签发回执一致。签发与采集共用原 QPS 预算，取凭据在采集排队前完成，避免续期解锁后突发发送。旧文件模式仍逐请求读取，32 KiB 上限修正为与有界读取一致；Kubernetes 凭据传输强制 HTTPS。监控挂载文件时明确记录它是“签发方凭据”，不误报为实际采集 Token。

只读资源权限及固定控制租约权限移交给 collector，签发 Role 仅允许 Worker 为固定 collector 创建短期 TokenRequest，不给予 collector 自行签发其他身份的权限。Pod 指标 GET 从全局 ClusterRole 收窄到已声明 namespace 的 Role，节点指标维持集群级 GET。渲染合同验证独立身份、固定签发目标、只读范围、Worker 数量及现有部署数，未用修改 Golden 图来通过。

`collector-native-rbac-final-bound.json`/`.log` 是实际 Orbstack Kubernetes API 验证：在随机新建的自有 namespace 中，只创建 SA/Role/RoleBinding，真实 Worker 凭据可控 Job 而不能读取采集 Pod，真实 collector 能读取 Pod；对创建 Job、删除 Pod、读取 Secret、创建 Role、签发 Worker 凭据等请求的 SelfSubjectAccessReview 为拒绝。来源签发 Role 对 Worker 自签发同样拒绝，固定 collector TokenRequest 实际成功。明确核对该 namespace 无 Pod/Secret，按集群 UID、namespace UID 与 owner 标记清理并确认不存在，主 namespace 身份未变；没有部署应用、创建全局 RBAC或验证所有来源类型。实际租约/17 GVR 全链及最终 Chart/image 组合仍待整批验收。

单元/合同依据见 `collector-unit-contract-race.log`（action/app/Kubernetes/bundle/contract 五包；沿用 Makefile 对容量/native/replay 套件的分离），最终凭据边界补充见 `collector-focused-qualified-race.log` 和 `collector-app-final-race.log`。续期使用内部测试时钟验证，不冒充十分钟实际等待；真实 Kubernetes 记录证明签发、认证和所选权限。首个 native 尝试因未使用导入编译失败，未创建 Kubernetes 对象，日志保留。各次 native 成功尝试均保留各自清理记录，不覆盖失败。

这是凭据隔离检查点，不是 L04 完成：仍需对配置的来源执行准入检查并持久化回执、接通接入与轮换页面及凭据引用材料，完成适用视觉和整批独立复审/发布。未切换主环境包。完整源码绑定与边界见 `collector-credential-checkpoint.json`。

## 核心来源只读准入与回执检查点

迁移 82 增加只追加的租户隔离权限回执；worker 可写、API 只读。回执绑定来源/凭据修订、权限范围摘要、实际凭据摘要和端点摘要，审计只包含检查 ID、来源修订及结果。当前来源页独立展示权限核验与采集观测；非 Kubernetes 来源如实显示尚无适用证明，不继承核心来源的准入结论。

实际 Kubernetes gate 见 `permission-native-core-final.json`/`.log`：有业务写权限的 Worker 被拒绝，仅有 Pod 读取权限的 collector 被拒绝；明确授予全部 core 读取权限后，51 项资源权限检查通过；撤销 namespace 核心读取授权后再次核验失败，带准入门禁的 Pod GET 也被拒绝。临时 namespace 和本测试创建的只读 ClusterRole/ClusterRoleBinding 均已按集群 UID、owner、对象 UID 检查并清除；主 namespace 身份未变，未安装应用或创建 Pod/长期 token Secret。此前 `permission-native-negative-01` 仅验证拒绝场景，`permission-native-core-01` 增加完整通过/撤权；它们保留各自范围。

`permission-runtime-final-race.log` 的四组真实 SQL/Worker 机制测试通过；17 GVR 的采集证明同时要求当前修订已通过的权限回执。Kubernetes TLS/授权响应仍是明确的协议夹具，不将其称为真实集群安装验收。不可变/租户隔离/API 禁写、过期/停用/修订失效及审计均经实际受限数据库角色验证。`permission-final-unit-contract-race.log` 的五个相关包通过；凭据固定、轮换拒绝、回执过期和失效凭据检查有针对性测试。`permission-web-unit.log` 为 13 组前端状态检查，类型检查通过；新增列尚无像素/浏览器验收。`permission-generated-check.log` 和 `permission-migration-final.log` 分别为生成物一致性、迁移连续性/角色/升级检查。

失败记录保留：runtime attempt-01 的夹具错误地在非控制 namespace 授予 Lease 更新；attempt-02 的审计字段名触发既有敏感字段保护，删去冗余的凭据修订审计字段后成功（修订仍在私有回执表，审计按检查 ID 关联）；迁移初次检查拒绝新增 Down 段，改为仓库规定的仅 Up 迁移，实际 Up SQL 未变。

权限证明是检查时点的证据，缓存至多 5 分钟，并受凭据到期前 15 秒限制；没有声称实时撤权或持续授权证明。检查覆盖声明 namespace、固定控制 Lease 和核心集群读取权限，不证明未知 namespace 中不存在其他权限，也不等同日志/指标工具、外部来源或最终 Chart/image 准入。凭据变化/回执过期后，后续网络读取与快照发布均需再过门禁；失败不回退到 Worker 或匿名凭据。完整源码绑定及剩余项见 `permission-admission-checkpoint.json`。接入/编辑/轮换页面及可信凭据引用材料仍待做；整批未完成，未构建新包、未切换主环境。

## 凭据引用与运行材料绑定及轮换页面

登记中的凭据引用（openbao:// 路径 + 凭据修订）此前只与运行配置声明核对，采集器实际读取的凭据文件没有任何可验证的关联：轮换后安全停止依赖人工更新运行配置恢复，且"保存成功"无法与新凭据实际生效区分。本轮补上可验证的绑定并接入页面操作。

凭据信封升级为 `ops-source-http-credentials/v2`，在既有 Basic 字段上声明其所属的 `authRef` 与 `credentialRevision`；v1 与不透明 bearer 文件继续可用，但如实显示为"未声明绑定"，不会被当成已验证。Worker 每次核对登记时读取凭据文件的声明绑定：/v2 信封与登记引用不一致即证明材料错误，按既有登记不匹配语义整体停止（fail closed）；文件不可读仍交给范围探测降级，不静默信任。bootstrap victoria-trust 在业务值携带 AuthRef/CredentialRevision 时把绑定盖章进客户端凭据 Secret，缺省保持 v1 旧格式。

迁移 83 新增只追加的租户隔离凭据观测表（Worker 可写、API 只读、不可修改删除），Worker 在核对通过或材料变化时记录生效修订、材料摘要与状态，30 秒心跳保鲜。来源列表为 Kubernetes 来源复用只读权限回执（已绑定凭据修订）推导生效状态，其余来源读取新观测：登记修订前进而运行观测落后时显示"轮换已登记，运行材料待生效"，两者一致且新鲜才显示生效，同时展示登记凭据修订、运行生效修订与材料摘要前缀。管理页来源表新增"凭据生效"列，并接入 step-up 保护的登记凭据轮换操作；轮换成功弹出明确警示——登记不等于生效，以运行生效修订为准。

`credential-binding-integration-race.log` 为真实 Worker/SQL 闭环：v2 信封绑定修订 1 生效；轮换后 Worker 降级停止；仅更新运行配置声明（声明=2、文件=1）跨复核周期仍停止——保存成功不被当作新凭据生效；材料文件更新为 (rotated,2) 后恢复且列表显示生效修订 2 与材料摘要前缀。单元/合同、迁移连续性/角色（经迁移 83，交付基线更新为 latest=83）、生成物一致性与前端 72 文件 405 测试通过，见 checkpoint 所列日志。失败记录保留：bootstrap 信封测试先把 JSON 数值修订解码为字符串断言（测试修正为 map[string]any）；迁移连续性门禁先因交付基线仍标 82 拒绝（按门禁更新为 83）；前端组件测试首跑误用不存在匹配器并以全文匹配长文案（改为 toBeNull 与正则）。

边界如实：绑定仅对 /v2 信封可证明，存量 v1/bearer 无法证明一致性、显示"未声明绑定"；"生效"证明采集器绑定到所引用的材料修订，不证明该材料能通过后端认证（认证仍是采集观测/范围探测的职责）；Kubernetes 来源无文件信封，运行材料证明复用只读权限回执（时点性、至多五分钟新鲜）；新列与轮换操作尚无浏览器/像素验收，未演练真实 OpenBao/Victoria 密钥轮换；prepare-migration-source 闭包漂移属新迁移预期，留待候选包准入证据。未构建新包、未切换主环境。完整源码绑定与边界见 `credential-binding-checkpoint.json`。

## 凭据页面浏览器验收与真实 Victoria 轮换演练

真实 Chrome（系统二进制、无头）+ 原生会话 + 实际 Foundation + 隔离 PostgreSQL 驱动来源页新列与轮换操作，见 `credential-browser-attempt-02/`（最终通过）与 `credential-browser-attempt-01/`（保留失败）。四组检查通过：effective/undeclared/unavailable/pending 四行凭据状态由真实 attach 查询渲染；轮换按钮在引用非法时保持禁用；页内 step-up（密码+TOTP）走真实挑战接口完成后轮换 POST 200；轮换后该行显示登记修订 2 与运行生效修订 1 的差异及未生效提示，整页刷新后保持。SQL 复核 credential_revision=2、revision=2、不可变历史=2、轮换审计=1。展示状态行的观测记录为 SQL 播种，attach 查询、轮换、step-up 与持久化均为真实链路；Worker 写观测的真实闭环见上一节集成日志。截图为运行态证据，逐切片像素比较保持 not_verified；1440px 视口下既有"登记状态"表头换行属外观观察，本轮未改布局。

真实轮换演练用本机 Victoria 单节点镜像（TLS + 原生 Basic）：bootstrap 生成的 /v2 信封材料对真实后端认证 200、陈旧材料被真实服务 401 拒绝；服务端密码轮换（容器重建）后新信封 200、旧信封 401，两腿均过（`credential-victoria-drill-password1/2.log`）。演练容器与本地 TLS 材料已清除。未演练真实 OpenBao 路径同步；redfish/deepflow/victoria-logs 材料对真实后端的认证未验证。两次容器启动失败（flag 拼写 `-httpAuth.userName`、缺 `-tls=true`）发生在任何断言前，已修正并如实记录。

完整源码绑定与边界见 `credential-acceptance-checkpoint.json`。整批仍未完成：统一回归、独立复审、唯一候选包、ARM64 安装/自动解封/重启验收与主环境切换；AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备保持延期。

## 资源详情与工作台贯通核对（L06）

结构核对结论：详情页归属摘要与归属抽屉共用同一 `useServices(canonicalId)` 查询与后端投影，一致性由构造保证并在运行时复证；详情页关联告警/故障按 `resource_canonical_id` 过滤，与业务服务归属过滤匹配同一规范身份，资源视角与归属视角对同一条记录不可能分叉；工作台入口经 `href()` 统一携带 clusterUid 与 canonicalId，Pod 门槛仅作用于日志/指标，网络观测工作台在本构建已开放。

`resource-detail-browser-attempt-04/` 为真实 Chrome + 原生会话 + 实际 Foundation + 隔离 PostgreSQL 的通过记录（资源元数据信封为声明的夹具，归属/告警/故障读取全部真实）：详情摘要显示该规范身份的真实业务归属；从详情打开的抽屉与摘要一致（服务/环境、团队/负责人）；关联告警现象与故障 ID 来自真实按身份过滤的读取且故障 ID 可点击；三个工作台入口均携带身份并正确落入 /observe/logs；无归属、无事件的资源保留真实空态。SQL 复核轮后服务 revision=1、不可变历史=1、告警/故障行未变——本轮只读。失败记录保留：attempt-01/02 为脚本抽屉容器选择器漏掉 antd 头部（失败截图证明抽屉本身渲染正确）；attempt-03 误按过时假设断言网络工作台关闭，本构建已开放 /observe/network，改为要求全部工作台入口携带身份，产品无需改动。

边界如实：逐切片像素比较仍 not_verified；日志工作台本轮仅验证身份交接，其内部流程由既有组件测试覆盖；关系与影响、图浏览两个标签及非 Pod 资源详情未在本轮演练。完整源码绑定与边界见 `resource-detail-checkpoint.json`。整批剩余：适用通知闭环（L14）、统一回归、独立复审、唯一候选包、ARM64 安装/自动解封/重启验收与主环境切换。
## 通知路由、受控测试与投递回执（L14 条件子集）

按批次条件"结合实际依赖、按真实完成情况纳入同批发布"，本轮实现并验收了 L14 中归属通知闭环的最小子集（C-093/094/109/110/111/112/113/114）：通知通道、按业务服务归属的路由、受控测试与投递回执/重试。静默规则（C-115/116/117）与告警规则关联（C-118/119/120）属 P7-03 更大范围，不在本批条件验收内，保持未实现并如实记录。

通道端点是机密：仅接受一次、以 Transit 信封密封存储、任何 API 只回显摘要；通道启用/轮换用乐观修订。路由绑定业务服务与通道并按严重度过滤；Worker 每 10 秒遍历租户，对尚无投递记录的 open 故障按**当时的**业务归属解析路由并派发，部分唯一索引保证并发/重复扫描不重复派发。出口默认全拒（NOTIFICATION_ALLOWED_CIDRS / values notifications.allowedCIDRs，空即拒绝一切），范围外端点不经网络即失败。回执如实三分：2xx 送达、连接/4xx/5xx 失败、**超时为未知**——未知在重试确认前不改判；重试按次递增并审计。受控测试向通道真实发送一条测试通知并落独立回执；验收使用隔离 TLS 接收端，不触达真实人员。8 个端点经正式 Foundation 合同路由暴露（OpenAPI 同源生成），写操作走 notification_administration step-up（迁移 85 扩展操作集）。平台管理页新增"通知路由"标签（全局导航保持冻结原型不变）。

修复后复验以 `notification-delivery-race.log` 为准（含迟到路由逐 (故障,路由) 补发断言）；修复前的通过记录保留为 `notification-delivery-race-prefix-fixes.log`。该闭环为真实 SQL/隔离接收端：按当前归属路由派发（接收端载荷含规范身份与 warning 严重度）；三条路由分别送达/失败(500)/未知(超时)；二次扫描不重复；重试后未知转送达(attempt=2)；受控测试独立回执；范围外端点 fail closed；通道列表只见摘要不见端点；创建/测试/重试均有审计。单元/合同、迁移连续性（经 85，基线 latest=85）、生成物一致与前端 73 文件 408 测试通过。失败迭代如实保留：路由 INSERT 缺 status；主机的 hostOf 未剥离端口导致全部"范围外"；隔离接收端自签证书被如实判为 x509 失败后引入测试专用可注入客户端（生产仍全量校验）；挂起接收端初始未挂起；空体重试的挑战摘要与实际空请求体不一致；连续 step-up 需逐窗口等待 TOTP；migration 51 的操作 CHECK 约束需迁移 85 扩展。

边界如实：仅 victoria 通道类型（webhook）；静默与规则关联未实现；通知页面无浏览器/像素验收（组件测试覆盖）；未演练真实 OpenBao Transit 密封（测试用内存保护器，生产经 OPENBAO_MODEL_TRANSIT_KEY 真实 Transit）；L14 整项仍为部分完成，不因本子集宣称完成。

## L09 残余核对结论

L09 批内条件子集（"资源与业务归属关联"）经核对已完成并验收：告警/故障列表的 businessServiceId 过滤按当前完整授权服务的稳定资源关联读取（13 组真实 SQL 竞态，归属轮），资源详情关联告警/故障与归属抽屉一致性在 L06 轮复证。L09 工作流其余大项（九类 Kubernetes 配方复用、故障协作动作、冻结证据、反例与回放准确性门禁）属独立进行中的工作流，不因本批条件发布而恢复或宣称完成。详细边界见 `resource-detail-checkpoint.json` 与归属轮检查点。

## 统一回归结论

更正：原始记录为 239 通过、26 失败、52 跳过；其中 23 条失败直接报缺少环境依赖，2 条为父测试失败，其余接口测试同时出现 incident-page/v2 数据形状不符及详情状态断言失败。不能将全部失败归为同一合同缺陷；此前“全部在 c5c588c8 同样失败”的归因因缺乏逐例保留的执行证据而撤回。原始 jsonl 保留不变，详见 `regression-classification-corrected.json`。本批全量集成回归门禁尚未通过，不据单元检查或子集通过放行。

## 早期统一回归与独立复审（非最终放行结论）

首轮全量回归暴露 60 个集成测试失败，根因为本会话引入：`NewNotificationAdminRouter` 在通知服务未配置时使 Foundation 构造报错。已修复为路由挂载但 fail-closed（503），并抽查恢复。独立复审（`independent-review-20261201.md`）确认 4 项真实缺陷均已修复：通知投递客户端不再跟随重定向（出口允许表不可经 302/307 绕过，重定向即最终响应记失败）；错误映射补 default 并清除死分支；回执摘要按 rune 清洗控制字节防止插入失败引发重复派发；派发队列改为按 (故障,路由) 逐路由积压，新启用路由为既有故障补发一次且不重发既有路由（集成断言覆盖）。复审同时确认无 SQL 注入、无 RLS 缺口、无密钥泄露路径、乐观修订无双跳；业务服务 operator 写路径为既定设计。剩余边界（DNS 二次解析理论绕过、至少一次派发语义、回执行可变但审计保留历史）如实记录于复审文件。


## 本轮复审结论更正

此前独立复审中的“无密钥泄漏”“并发无重复发送”和 DNS 风险可以延期的表述不作为最终放行结论：后续复审发现真实可达缺陷，已开展修复与复验。相关页面像素比较是本批必验项，仍未通过，不能改成批外；来源接入/编辑、集群维护、适用详情状态等原计划缺口继续保留。通知真实浏览器提交与独立 OpenBao 权限链必须取得实际证据，内存保护器不能替代。新通知配置使用独立 `notifications.transitKey`；先由发行/安装控制面以 `opsctl openbao configure --notification-key <专用密钥名>` 配置已有的不可导出 aes256-gcm96 密钥及双工作负载 ACL（与既有 MFA 配置一并提供），API 可加解密、Worker 仅解密。配置值只有密钥名称，密钥内容不进入发布包。唯一候选包、迁移源准入、ARM64 安装/自动解封/重启及主环境切换均未执行。


## 后续复审修复（源码，尚未部署）

修复了通知页面验证请求头遗漏，并把空体操作绑定为实际空体；真实浏览器随后发现的共用验证表单 ID 冲突，也已在 NativeStepUpControl 中用唯一 Form 名称修复。新增拨号期校验：只解析一次、只连接已允许的字面 IP，保留原 TLS 主机名验证，禁用代理和重定向；回执不再保存接收端正文，只保留受控状态/错误分类。

派发改为按实际匹配严重度的 (故障,路由) 取队列，每对发送前取得事务锁并复证当前通道、归属、集群、租户与所有 firing 来源的有效范围。每条回执独立提交，不用整轮事务包住全部网络请求；普通双 Worker 并发不会重复发送，来源失效/范围撤销、路由或通道停用、解除归属都会阻止后续重试。进程在请求已到达、回执尚未提交时崩溃仍有不确定窗口，未宣称网络精确一次。原轮次 45 秒与单次 8 秒预算的冲突已修复为发送前预留时间，并以有界独立上下文保存取消后的 unknown。

进一步复审发现 HTTP 写与外层幂等台账分属事务，已修复：通道创建/更新和路由创建用 Service 副本与 pgx savepoint 加入现有事务；受控测试/重试复用 DispatchExecutionOnce，在原请求上下文内提交授权和一次性声明，成功后才进入最长 20 秒完成窗口。正文/身份授权在 replay 前仍复证；派发后持久失败为 execution_unknown，同 key 不会再发送。新增真实 SQL 反例覆盖提交前取消、提交后取消、完成数据库故障及业务随台账回滚。

通知使用独立 Transit key 和各自的 projected identity。真实隔离 TLS OpenBao + 实际 Kubernetes TokenReview 已验证：API 加密、Worker 解密；Worker 加密/MFA 密钥访问、跨租户 AAD 均被拒绝。既有角色只可增加明确配置的已验证策略；专用密钥配置已接入 Chart、正式安装 schema 和 opsctl。临时容器、命名空间和 TokenReview binding 均清理，主环境身份未变。首次演练的二进制路径错误及主机回环 Kubernetes 地址配置失败均保留原记录，未改写为通过。

Kubernetes 凭据“生效”投影改为复用当前修订、范围及有效期内通过的权限回执；失败/未知为不可验证，过期为 stale，停用为 disabled，不再凭相同修订号推断生效。全部既有回归记录按原始 jsonl 重新分类，未解决的接口断言和环境准入仍保留，未以“既有问题”豁免发布门禁。

本批必须完成的原型逐态视觉、来源新增/编辑与集群维护等剩余功能、全量回归、最终整批独立复审及唯一 ARM64 候选安装验收继续保留。没有构建新安装包，没有切换主环境。


本轮修复验证已通过：9 个相关 Go 包竞态检查，73 个前端测试文件共 414 项，TypeScript/构建及生成物比对；真实 SQL 的并发/撤权/混合来源/取消/提交故障反例及原幂等台账；真实 HTTP 同 key 重放；真实 Chrome 四项写操作（登记通道、受控测试、重试、登记路由），SQL 复核通道=1、路由=1、尝试=2。最终只读复审未发现本轮修复范围内的新阻断。浏览器首轮失败暴露表单 ID 冲突，保留失败，不称为像素验收；真实 OpenBao 的失败演练与最终通过记录均保留。

详细修复验证与运行日志由本机独立证据集合保存：`~/.codex/state/plugins/codex-security/scans/platform/artifacts-40c39039fac06b54a716be61f61c423d8c067bc5b12ce2a3086310b08399b026/artifacts/notification-review-fixes/verification.json`。这些是修复范围的证据，不替代本批尚未通过的统一发布验收。可复跑的测试及浏览器驱动均随源码提交。

## SP05 接口与权限回归闭环（2026-12-01）

本专项完成，未部署。最终证据为 `sp05-interface-closure.json`，相关真实隔离 PostgreSQL（schema 85、API/Worker 受限角色）竞态回归 38 个顶层用例、64 条终态记录通过，失败 0、运行中跳过 0；7 个相关单元/合同包及静态检查通过。旧全量回归原始日志保留，不改写为通过。

根因分开处理：旧测试把故障详情对象按分页数组合同校验，并给整集群授权却要求跨 namespace 拒绝；现在分别校验列表/详情合同，并用真正的 namespace 受限授权验证拒绝。实现确有另一处不一致：列表仅给整集群授权返回 namespace 为空的对象，而详情及 Scope.Allows 允许集群内所有 namespace。现统一普通列表权限语义，保留助手聚合结果下钻的原查询 namespace/资源范围。无需迁移或改动公开合同。

新增原生账号、真实会话及受限 SQL 角色反例：跨账号分页游标、篡改过滤条件、跨集群/租户、撤权后详情与旧游标读取；合并故障任一关联 Finding 越权时，列表隐藏，详情/时间线/证据/待办/RCA/修订列表均拒绝。下钻两组实际 Worker 结算及 SQL 聚合测试证明资源范围、namespace 范围及集群对象选择不会变成整集群查询。既有修改、幂等、并发撤权、合并拆分、来源撤权与 SIGKILL 租约恢复均在本次相关回归内。

失败尝试保留：第一次补充夹具只修改 SQL namespace，未同步 JSON payload，已同时修正；扩展下钻夹具起初省略原生 scope 合同必需的 namespaces 字段，改为显式空数组；空 namespace 选择会继承当前来源授权范围，因此最终以 apps 加集群对象为原范围、other 为越界反例。首轮相关回归另遇真实归档地址未配置，最终选择明确排除此真实来源门禁，未改测试为跳过/通过。全部命令、排除清单、来源哈希和边界见检查点。

尚未通过的是独立的真实分析器/Kubernetes 故障注入/归档来源验收，逐项列在检查点 excludedFromSelection；子进程专用入口由已通过的 SIGKILL 父用例调用，不单独执行。本专项不替代全项目全量回归、页面视觉、最终独立复审或唯一候选包 ARM64 安装验收。主环境和现有包未改动，受保护测试库按既有审计保护保留。

## 页面地址与凭据接入、动态运行闭环（2026-12-02）

按用户明确选择实现页面直接接入新来源，不以登记既有来源替代。迁移 86 保存不可变、租户隔离的密封连接材料；API 仅可加密，Worker 仅可解密。新写端点复用原生会话、CSRF、正文绑定二次验证、乐观修订、幂等和审计。完整正文以私有会话密钥绑定，Transit 明文和临时凭据信封均带私有随机 nonce，避免无密钥摘要变成弱密码验证器。现有通知出口防护提取为共用实现，仍禁止代理、跳转和 DNS 二次解析绕过。

Worker 按当前 SQL 修订装载，无需逐来源更改部署配置。未准入的 Kubernetes 在进入候选前单独排除，既有健康配置不变；新来源、重新启用、回滚和材料保存统一检查采集器冲突。停用/换代先退出旧采集器再清理私有明文。来源修订失效后，停止回执仅能关闭该采集器已存在的证明且强制为负面观测，不准许旧采集器继续写成功覆盖。

`source-managed-live-attempt-11/source-managed-live-owner.json` 为最终真实运行门禁：三阶段退出码均为 0，实际隔离 TLS OpenBao、Kubernetes TokenReview 和生产 sealer 工厂验证权限分离及 AAD。实际原生账号 API→受限 SQL→真实 Kubernetes Worker 覆盖 17 类 core list/watch、ConfigMap 同名新 UID、启停重连、凭据轮换、私有旧材料清除、Worker 重启后的新时间点采集与撤权重放拒绝。归档依赖使用缓存准入镜像启动的隔离 SeaweedFS TLS/IAM 测试实例及实际 Transit；不外推为生产保留/灾备验收。另一个租户的明确 TLS 协议夹具仅用于拒绝场景：身份可读、core SSAR 拒绝不会替换健康 CollectorID；单独轮换引用缺材料可写入实际数据库负面回执，健康来源继续工作。这一反例不是第二个真实 Kubernetes 环境。

最终 gate 的 OpenBao 容器及拥有的 Kubernetes namespace/RBAC 已核对 UID 和 owner 后清理，主 namespace UID 未变；实际私钥/JWT/root token 与公开证据逐项比对未发现匹配。含审计/保护归档的测试数据库与测试归档按既有保护规则保留，不绕过清理门禁。没有触碰主环境的业务配置、数据或密钥。

`source-maintenance-browser-attempt-05/report.json` 为首次完整通过的真实 Chrome→原生 Foundation→隔离 SQL：新建待验证、范围编辑、启停、回滚、引用轮换、集群版本编辑及刷新持久化，另直接填写 HTTPS/CA/用户名/密码，修改材料使旧证明失效，提交成功后凭据不回显。最后当前构建的 attempt-06 重复验收也已完整通过。连接探测为明确的 TLS Basic 协议夹具、封存为内存保护器，不称其为真实 Victoria 或真实 Transit；真实封存由上述独立 live gate 证明。截图为浏览器交互记录，visual 仍 not_verified。

`source-final-integration-race.log` 为迁移 86 下的六组顶层专项（七个终态）回归，包括源修订/审计、材料原子性、四种激活入口防接管、运行重绑定、引用材料绑定、历史停止覆盖及跨租户保护。`source-managed-query-sql-final.log` 补充固定矩阵协议正例：空数据不能准入；真实隔离 SQL 只对完全匹配当前端点/修订/范围的有效证明投影 verified，轮换不继承旧准入。这不是实际 Victoria 后端验收。动态查询的正例 UID 来自已观测资源，不凭空构造或用空数据放行；分析模板和 L7 不自动准入。

`source-web-final-tests.log` 为 422 项全量前端测试通过；最后 UI 原生限制调整另经类型检查与四文件定向复验。`source-go-final-noncapacity.log` 为本地标准单元范围通过，明确排除 Makefile 既定容量/原生门禁；早先误含容量的 `source-go-final.log` 因主动终止大规模 graph 用例记录失败，不改写该日志。相关竞态与合同/Chart 渲染、生成一致性分别见 `source-final-related-race.log`、`source-contract-final.log` 和 `source-check-generated-final.log`。

独立只读复审发现并修复三项真实问题：未准入来源拖停全部旧来源、临时凭据缺随机绑定形成密码指纹、缺材料观测违反数据库约束。最终复验未发现剩余代码阻断，具体依据见 `managed-source-review-20261202.md`。失败记录均保留：浏览器 01/02 的验证路径、03 的重复验证表单；live 01—06 的引导/raft/TokenReview 夹具问题，07 的归档依赖遗漏，08 的停止覆盖缺陷，09 的验收 SQL 误用审计列名；10 为修复前新增隔离反例前的通过记录，11 才是最终反例齐全的门禁。

此检查点不宣称整个 L04 或整批完成。页面像素、外部 VictoriaLogs/DeepFlow/Redfish live、组件检查/受控补装及整批余项保留，迁移源准入在唯一候选制包时更新。尚未重建发布包或切换主环境；AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备继续延期。准备与使用条件见 `docs/release/managed-source-connections.md`。

## 静默窗口与告警规则关联（L14 条件子集，2026-12-03）

按主协调智能体确认的四项决策实现并验收 L14 剩余子集 C-115/116/117（静默）与 C-118/119/120（告警规则关联）：静默窗口、规则关联、抑制追溯与到期补发。复用既有通知通道/路由/回执/重试链路（迁移 84/85），未改写其行为；迁移 87 新增三张租户隔离表（silences / rule_links / 只追加 suppressions），`docs/release/delivery-baseline.json` 迁移基线同步为 87。

**静默语义（与主协调方确认）**：匹配条件为范围三元组——已注册集群（必填）、可选 namespace、可选规范资源标识；窗口为绝对 RFC3339 时点（存储 timestamptz，页面按 UTC+08:00 录入），到期由派发判定即时生效，不依赖页面或 Worker 任务。窗口内命中的 (故障,路由) 对不发送，并在认领锁下写入首个决定该抑制的静默记录；抑制记录不是回执、不满足派发去重谓词，窗口结束或到期后的下一轮扫描自动补发未投递故障（与既有"新启用路由补发"一致）。窗口内的显式重试（:retry）返回 409 SILENCE_ACTIVE 并引用静默名，同幂等键重放同一拒绝且不发送；结束静默后新键重试放行。多条静默/关联同时命中时任一即抑制，追溯记录首个决定规则。PATCH（EXT-NOTIFY-SILENCE-UPDATE-001）仅允许在未结束时修改结束时间与原因，范围身份与开始时点不可变；合同族无 DELETE——结束是终态，历史与审计保留。规则关联（C-118/119/120）按受控匹配（rule_id 精确 / rule_family）+ 范围登记来源规则身份：创建/启用不改变任何通知行为，停用后该规则在范围内的新故障派发被抑制（同一 409 语义同样作用于显式重试），恢复启用即继续；来源事实永不改变。全部写操作走原生会话 + CSRF + notification_administration step-up（正文绑定）+ 幂等台账 + 修订并发控制 + 审计；读路径仅平台管理员。抑制记录 worker 只追加、API 只读；跨租户由复合外键与 RLS 双重隔离。管理页通知标签新增静默窗口、告警规则关联、抑制记录三节，"抑制记录"即"某条通知为何没有发出"的可查询答案。

`l14-silence-integration-race.log` 为真实隔离 PostgreSQL（schema 87）+ 原生账号 HTTP 链 + 隔离 TLS 接收端的通过记录：范围准入（未注册集群、他租户规范资源 400）、匹配/资源不匹配/namespace 不匹配、未开始窗口不抑制、窗口内抑制 + 抑制追溯 + 按 incidentId 查询、到期后补发且追溯保留、既有回执不重发、重试拒绝 + 同键重放一致、结束静默后重试 attempt=2、修订过期 409、结束终态与同键重放、重复提交同键同视图且单行、并发修订一胜一 409、规则关联停用抑制/规则身份不匹配不抑制/恢复启用补发、家族匹配、停用关联下重试拒绝、审计齐备。失败迭代如实保留：迁移 87 首版对复合唯一键使用单列内联 REFERENCES 被拒绝（SQLSTATE 42830），改为表级复合外键后通过（该改动同时使跨租户引用在数据库层不可表达）。

`l14-silence-unit-contract.log`：notification/httpapi 单元与合同包、OpenAPI 约定、投递准备与生成物比对门禁通过；`l14-silence-web-tests.log`：TypeScript 检查与 78 文件 439 项前端测试通过（含静默三节的新组件行为：窗口状态按绝对时间推导、抑制来源区分静默/停用关联、结束静默与启停关联绑定精确修订、窗口以 UTC+08:00 录入并提交绝对时点）；`l14-silence-migration.log`：forward-only 连续性、迁移角色与从迁移 1 升级检查（经迁移 87）通过；`l14-notification-delivery-regression.log`：既有通知闭环回归在迁移 87 下通过，派发链路无回归。

边界如实：静默/关联页面无浏览器与像素验收（组件测试覆盖，逐切片像素比较保持 not_verified）；未演练真实外部通知接收人；`prepare-migration-source` 闭包漂移属新迁移预期，留待候选包准入证据；ui-v12 原计划的 task-progress/contracts 快照与 ledger 状态更新留待主协调智能体整合；L14 整项仍受本批统一回归、独立复审、唯一候选包与 ARM64 安装验收约束。未构建新包、未部署本批源码、未修改主环境。
