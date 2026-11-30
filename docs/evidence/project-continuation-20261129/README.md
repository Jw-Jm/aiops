> 后续状态：2026-11-30 已由新一轮接续完成当前源码包的限定 ARM64 门禁与独立复审，并晋级唯一包 `3c5fab4e…`。见[接续终态](../arm64-release-qualification-20261130/README.md)。本目录原 80 候选失败、原暂停点及临时材料记录保留原结论，未改绿。

# 当前非延期范围连续推进：代码修复通过，发布门禁未闭合

本目录从 2026-11-29 开始记录。用户暂停后于 2026-11-30 恢复；五小时额度按目标的实际活跃工作时间计算，不把暂停时间算入工作额度。当前证据不代表整个产品完成。


## 当前裁决

`80b70033…` 候选未放行。四个正式安装阶段、真实来源/权限/历史归档和三类自动解封重启均已通过，但后续持续访问出现 403；严格观察及另行区分正常续订缺口的限定观察条件都按预期拒绝。候选的可安装载荷已删除，清单、签名、冻结源码绑定与失败史保存在 `candidate-attempt-05-lifetime-failure/`。本地仅剩 `artifacts/current-release/arm64/` 的旧 `f0eb2cf8…` 当前包，主环境未替换。

随后复现并修复了工作负载 TLS 连接池缺陷：更新证书不会更新已经握手的长连接。连续调用可将旧连接保持到叶证书过期，服务按当前时间验证旧证书后正确拒绝。新实现按证书更换连接池，保留当前证书有效性/撤销检查、正常 keepalive 及在途响应；最后一个在途响应关闭后回收旧池，应用于 Graph、调查与命令执行的托管 mTLS 客户端。

回归用实际 TLS 连接证明：旧实现复用过期身份返回 403，新实现使用新证书继续返回 200；新连接仍复用，旧在途响应正常结束，身份不可用时不发送请求。主机竞态、全量 Go 单元、静态检查及断网/只读/非 root 的 **Linux ARM64 原生回归通过**。见 `workload-transport-rotation-regression.log`、`workload-transport-linux-arm64-regression.json`、`final-go-unit-suite-v6-unreleased.log`。这证明代码机制，不代替修复后签名包和长寿命 OpenBao 实机验收。

当前修复源码已进一步完成三个 Linux ARM64 程序的离线重建：Go 1.27.1、99 个模块、5,634 个运行输入，在操作系统网络拒绝和初始空模块/构建缓存下重建，三份程序与冻结源码参考构建逐字节一致；当前对应源码为 `sha256:cf24c7073a724f15387d1e000d61d59dc4cf74ccfdc6b1c9c17aabca31ed117b`。下一轮 34 项/102 文件的未签名材料也已准备，两个新 OCI 镜像中实际 ARM64 程序摘要核对一致。相对于退役候选，只有 API 镜像、Worker 镜像和第一方源码材料三个载荷变化；CLI 和三个 Chart 字节不变。见 `transport-runtime-offline-rebuild.json`、`transport-source-binding-verification.json`、`transport-material-verification.json`。这些是同一发布流程的构建输入，不是另一份安装包。

当前修复还已临时组装同一 `1.1.0 / ops-current-arm64` 安装格式，载荷 `sha256:3c5fab4e54d3312378aa8140a2a7c26d0e40ce8ececbaa936139bb6c75867599` 在 Linux ARM64 断网、只读、非 root 容器中通过独立公钥验签与全部 102 文件核验。仍未部署或放行，临时载荷已删除，仅保留签名元数据和可重建的原材料；本地仍只有原当前安装包。见 `current-source-package-check.json`。首次原生验签驱动的 64 MiB 临时空间不足，失败原文保留，改用隔离磁盘 scratch 后完成同一载荷核验，没有放宽验签或文件检查。`source-binding-verification.json` 明确记录当前运行源码与退役候选不同；原成功源码核验已保留在退役元数据中，不冒称新修复已进入旧包或候选。下一步须从已核验输入重新生成该载荷，补齐同源管理机附件，再执行受影响的干净安装/重启，并持续认证调用跨过真实叶证书轮换与旧证书到期，再决定晋级。

持续观测的两类结果没有合并：03:04 的首次失败响应丢失，不能精确归因；同窗口真实 watch 续订缺口已记录，未提升为完整历史。03:33 以后的 403 已有完整响应，不能当作正常来源缺口。新登录后的读取恢复也不作为代码修复或原门禁通过的证明。原始结果见 `final-recovery/steady-runtime-observation.json`、`final-recovery/watch-renewal-http-observation.json`、`final-recovery/capability-transition-observation.json`；条件和拒绝见 `runtime-observation-criteria.md`、`bounded-runtime-qualification-refusal.json`。

## 退役候选材料

- 平台版本 `1.1.0`，Bundle ID `ops-current-arm64`，仅 Linux ARM64。
- 退役候选载荷：`sha256:80b7003384ac8cb9dda1746b2bc105544ed3e18ffbd1520d3032c6c02b78c5c4`。
- 34 项材料、102 个文件、6,109,620,732 字节已验证内容；实际签名与文件核验见 `candidate-native-bundle-verification.json`。
- 验证使用交付的 Linux ARM64 安装器，在断网、只读、非 root 容器中运行；公钥取自包外独立信任目录。
- 冻结构建输入仍在 `artifacts/current-release/project-advance-20261129/`，用于定位和重建；可安装候选载荷已退役，不是另行维护的发行包。主环境未替换。

## 前一候选的实际证据

本节安装、残留重置、业务和来源记录对应候选 `bc7174a7…`。它通过干净重装及业务门禁，但后续 OpenBao 单独重建暴露归档准备失败未重试的问题，因此没有晋级。修复候选 `80b70033…` 后续在另一套干净 ARM64 目标中复验，持续访问门禁失败，亦未晋级；前一环境已停止，342 个受保护对象版本与私有恢复身份保留，未删除保护数据。

- 迁移 80：ARM64 隔离 PostgreSQL 空库初始化、79→80 受限账号前向迁移、旧记录保持、RLS/权限/重试控制通过。AMD64 准入和原生验收未更新。见 `forward-migration-arm64.json`、`migration-closure-renewal.json`。
- Go 运行物料：锁定 Go 1.27.1、99 个运行模块，在操作系统网络拒绝下，从初始为空的模块/构建缓存重建三份 Linux ARM64 程序，并与冻结源码参考构建逐字节比较。编译主机为 Darwin ARM64，不能称为 Linux 原生编译。该候选记录为 `runtime-final-v4-offline-build.log`；修复候选为 `runtime-final-v5-offline-build.log`。
- 调查器：175 个锁定依赖及原始源码/notice 完成离线准备；原生 ARM64 镜像内的 `/app/src` 通过全部 170 项测试。模型调用使用测试替身，不能代替真实模型链路验收。见 `investigator-native-acceptance.json`。
- Web：最新源码构建、ARM64 静态 HTTP/资源加载检查通过；复用的运行文件和上游源码与原签名材料绑定，旧上游文件逐字节比较。此项不是全部页面像素验收。见 `web-native-smoke.json`、`web-source-renewal.json`。
- 离线材料：原生安装器将签名包导入独立、受管的 ARM64 containerd 节点。导入前选定平台镜像记录不存在；控制面、CNI 和共享层内容不冒充全盘空白。见 `final-owned-node-cold-cache.json`、`isolated-native-import.json`。
- 完整残留清理：对先前已初始化数据库、OpenBao 和六组本地卷的测试安装，先核验新包和真实集群许可，再执行正式重置。六组卷及实际目录消失，新 namespace/installation ID、新私有材料重新生成，原集群许可复用。归档重置前没有对象版本，未删除既有保护证据。见 `residual-reinstall-cleanup.json`。
- 独立安装材料：从实际签名载荷解出安装源码、Linux 迁移工具/SQL 80、两个默认策略模块及 Chart 内的 15 个配方文件。后续初始化在 Git 仓库外执行。见 `detached-installer-source.json`。
- 重装后：新库迁移 80、创建首租户前四类业务记录为零；静态自动解封初始化通过，新密钥 ID 与旧安装不同，没有调用手工解封。见 `database-before-tenant.json`、`static-seal-initialization.json`。
- 原生来源：真实同 UID 的四类指标、样本时间推进、与 Kubernetes 原始日志匹配、namespace/container 身份及无凭据拒绝检查通过。此项只证明受测来源和采集范围，不证明完整历史窗口或所有元数据权限隔离。见 `native-source-qualification.json`。

## 本轮修复

1. 已核准 `pyroaring` 原始源码有缓存时，调查器准备器仍在线查询元数据。增加严格离线分支，按现有核准记录核对名称、版本、架构、路径和摘要；不下载、不改依赖版本、不放宽准入。
2. 原生认证包仍带未启用的 Keycloak 镜像和源码，通用导入被正确拒绝。当前候选去除这两项材料；Chart 规划只在明确原生认证且 Keycloak 禁用时免除该材料要求。旧认证、其他必要组件的缺失仍拒绝。
3. 对应源码归档遗漏离线安装根目录识别所需的公共 Profile，以及默认策略文件。已加入签名的 first-party source 材料，配方从签名 Chart 提取。
4. 本地卷清理仅按固定存储类名字判断。现在核对实际 `rancher.io/local-path` provisioner，并仅接受已支持的两个本地根目录和精确 PVC 路径模式；namespace、installation、PVC/PV UID、归属、CSI/共享外部存储拒绝条件继续保留。

5. OpenBao 短暂不可用时，归档准备失败只留错误键；资源 RV 变化后旧观测没有重试入口，图长期显示归档不可用。现将原观测保留在有界内存队列重试，Prepare 提交前不向采集器确认，原 UID/RV 与观测时钟不变；历史断连/缺口证明不提升为完整。定向竞态、原不可变冲突回归与全量 Go 单元通过，实际三类重启已通过；后续严格连续观察失败，见下文。

相关单元/安装回归见 `local-path-reset-regressions.log`、`final-reset-and-installer-tests.log`；v5 交付材料检查见 `final-delivery-check-v5.log`。新增 TLS 代码的检查单列为 v6-unreleased，不能合并成已发布制品通过。

静态检查还修复了两个维护缺口：`make lint` 原先把本地离线 Go SDK 的预期失败样例当作应用代码；现明确包含项目源码、生成代码、测试和开发渲染工具。旧 Shamir 兼容测试仍调用两参数初始化且缺 CRL 默认状态，现同步当前签名和真实配置语义，保留撤销开启、原到期设置及重复初始化拒绝断言。未改生产初始化或完整性校验；旧失败日志保留，定向兼容测试及最终 `make lint` 通过。见 `legacy-openbao-e2e-regression.log`、`final-go-vet.log`。

## 失败史和前置

- 初始 kind 内部 Docker 网络没有默认路由，节点启动失败；失败日志保留。当前使用专用桥接网络，节点 OUTPUT/FORWARD 的公网拒绝规则与平台 NetworkPolicy 分别验证；暂停后启动 OrbStack 已恢复并重测拒绝规则。
- 调查器测试驱动先后缺少 `py` shim、共享配置夹具；失败日志保留，补齐驱动输入后 170 项通过，未弱化产品断言。
- 首个候选被禁用 Keycloak 材料拒绝；第二个候选暴露 Chart 规划旧假设；第三个候选暴露独立材料与本地存储兼容缺口。历史清单、签名和失败回执保留在 `candidate-attempt-*`，对应失败载荷已删除。
- kind 初始 kubelet 服务 CA 与操作者声明的采集 CA 不符，测试节点管理员已将服务证书轮换至声明 CA；私钥未导出、证书校验未关闭。实际前置修复见 `owned-kubelet-trust-alignment.json`，后续输入改为读取受管测试节点的实际公共服务 CA。
- Kubernetes、DNS、可执行 NetworkPolicy 的 CNI、持久存储，以及安装管理机的 kubectl/Helm/ctr 是明确环境前置，不称作包内创建控制面或无 Kubernetes 部署。

## 修复候选当前进度与观察失败

最终修复候选 `80b70033…` 已在第二套干净 ARM64 目标（cluster UID `7d3082a2-6333-46de-916c-2cba2c8c1495`）通过实际脱离仓库的 bootstrap、dependencies、bootstrap-api、business 阶段。初始目标镜像记录为空，空数据库原生迁移到 80，归档初始无 bucket；独立新许可、新租户、新静态密钥，九类签名配方逐条真实 MFA 发布激活。记录位于 `final-recovery/`。

独立管理机附件已从同一冻结源码离线重建、签名并以包外公钥验证，绑定当时的候选载荷和 `opsctl-source`。不是第二个工具安装包；Go 运行物料的严格空缓存重建范围仍明确为 Linux ARM64。

真实业务/来源、已删除 UID 历史归档、角色撤权、负向预检、浏览器与三种重启验收均已通过，随后九十分钟严格采样观察在第 25 次能力检查中止：此前 24 次采样均就绪；2026-11-30 03:04:03 UTC 的复合能力断言为假，原驱动没有保存该次完整响应，不能反推具体标志或原因。03:04:26 已观察到自动恢复。严格稳定门禁仍为失败，随后完成独立能力/资源采样，716 次中 427 次未完全就绪，后半段为持续 403；进一步限定资格也拒绝，候选已退役。该诊断不替代失败门禁。三类重启的业务恢复观测上界分别为 38.538、30.636、75.135 秒，每类随后稳定观察至少 300 秒；三类均无手工解封。重启后原三份保护事实认证回读成功，精确对象版本、密文摘要和 COMPLIANCE 保留未变。见 `final-recovery/owned-restart-acceptance.json`、`final-recovery/protected-evidence-after.json` 和 `final-recovery/owned-archive-after.json`。没有完成的门禁仍保持待验，当前唯一正式包尚未被候选替换。新候选没有重做 Mac 物理宿主机重启，不将旧 40 项限定验收或旧 R04 自动提升至新候选。

项目总账已接入逐接口技术责任清单，检查合同编号、方法、路径和责任任务的完整对应，源文件变动会明确标记为与快照不同；缺失或错绑责任记录会拒绝生成。技术责任与新旧交付分离的三项报告回归、离线准备器回归及总账 `--check` 通过。打包后的非运行维护包括报告脚本、Makefile 检查范围和旧 OpenBao 测试夹具三处。均不在已签名运行源码输入中，源码绑定逐项列出差异；当时 5,633 个候选运行输入逐字节匹配；后续 TLS 修复又修改三个运行源文件并新增连接池源码，当前已不匹配，原成功证明留作历史，现报告明确为未制包修复。

恢复时另观察到内部归档错误分类不准确：依赖不可用可能被记录为摘要不匹配。见 `observed-followups.json`，当前未修复；实际恢复成功和对象完整性独立核验不因此扩大为全项目完成。

最后一次节点整体重启还验证了强身份拒绝：ARM64 kind 的启动脚本重新生成 machine-id，而此环境没有 DMI，kubelet 将其用作 systemUUID；同一 Node UID 因此出现硬件标识冲突，平台正确拒绝。失败原文保留于 `final-recovery/restart-attempt-02-machine-id/`。仅在本轮自建容器中，将模拟身份固定为初次已观测值，并在以后的新测试目标中提前完成这一前置；未修改平台规则或数据库历史。修正后重新执行的全部三种重启已通过，重启前后 systemUUID 严格一致。此操作是测试节点仿真配置，不是处理真实硬件变更的业务步骤。

## 保留边界

模型按用户确认维持待配置。AMD64、KubeVirt/CDI、Trace 补全、PyRCA 启用、生产 HA/灾备仍延期。主环境 `orbstack/ops-system` 的发布、配置和数据未被本次测试重装替换；本轮重装只作用于专用受管 kind 集群。已有非本轮创建的保护归档和测试残留未清理；本轮前一失败候选的保护数据已停用保留，不虚称全机零残留。

## 本轮环境收尾

本轮两套自建验收目标均已停止，临时浏览器和 Service 转发已结束，默认 context 为 `orbstack`。失败候选载荷及八处过期构建缓存已删除，本地只有一份当前安装载荷。前一目标停止前观察到 342 个保护对象版本，最后目标停止前快照为 1,210 个；COMPLIANCE 数据卷和包外恢复身份保留，不删除保护数据，也不声称全机零残留。主环境 namespace 和镜像集合复核未变。见 `acceptance-runtime-retirement.json`、`failed-candidate-retirement.json`、`owned-build-cache-retirement.json`、`main-runtime-after-candidate-retirement.json`。

接续所需的实际路径、门禁和禁止误用项见 [后续验收交接](next-release-qualification.md)。
