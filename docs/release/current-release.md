# 当前统一离线发布

2026-11-25 当前状态：集群授权与自动解封已实现，最终 ARM64 包已完成残留清理后的全新离线部署；重启验收正在执行，**尚未整体验收通过**。唯一当前安装包为 `artifacts/current-release/arm64/`，版本 `1.1.0`、Bundle ID `ops-current-arm64`，签名载荷 `sha256:f1870c692d8f1af9180face903f16c3012d6fea8770697014b7e5b0d99f0b720`；36 项材料、108 个文件、6,986,901,163 字节。原生 ARM64 断网验签、源码绑定、空缓存离线重建与对应二进制逐字节比对通过。11 个启用镜像均从该包导入，运行采用 `Never` 拉取策略。

授权只绑定真实 `kube-system` UID。同一集群可复用原许可；全新重装重新生成账户、数据和静态解封密钥，不恢复旧业务历史。发行方使用专用离线签发私钥及授权登记，无需单独部署 OpenBao。客户 OpenBao 已以静态密钥和 recovery shares 初始化，原生状态 `initialized=true/sealed=false`，正常启动不调用手工分片解封。

该包包含未提交工作区实现，以包外 `source-binding.json` 和包内对应源码的逐文件摘要绑定实际构建输入；源提交字段是起点，不代表全部构建源码。中断后重新核验的 11,762 个绑定文件仍与工作区一致，尚未执行 Git 提交或推送。

本轮入口为 **https://192.168.139.2:30443**，直接 HTTPS 浏览器登录已通过，无需临时转发。账户 `ops-admin`，口令与 CA、MFA、静态密钥备份位于仓库外受限目录 `~/.local/share/ops-platform/current-release-20261124/`。新环境已完成三阶段安装、九条标准配方签名激活、认证业务读取、四类平台指标及真实持久日志查询；最终构成基线为 12 Pod、11 Service、6 PVC。第二临时实例、独立负向集群及验收探针清理留证，不新增常驻授权、解封或代理服务。

[完整方案和 40 项标准](../plans/cluster-license-and-auto-unseal-20261124.md)；[签发与恢复运行手册](cluster-license-operations.md)。实际宿主机重启需协调窗口；独立复审由用户自行安排，两项完成前不宣布整体通过。AMD64 原生交付验收延期、模型待配置、KubeVirt/CDI 及原有延期能力保持既定边界。本机依赖 OrbStack Kubernetes，未验收无 Kubernetes 部署。

以下为 2026-11-23 历史基线，摘要、凭据目录和临时访问方式不代表本轮当前交付。

2026-11-23：唯一活跃 ARM64 包（载荷 `sha256:c491eeaa…`，含原生连续采集与全新重装入口）已在彻底重置后的空环境、空镜像缓存中完成三阶段离线安装验收与业务终验，当前平台正在运行。详见 [本轮证据](../evidence/fresh-install-20261123/README.md)。同日早间的采集配置扩展验证（载荷 `sha256:baf5f517…`）所在环境已在本轮重置中销毁（六组数据卷与命名空间删除留证），其证据保留为 [历史采集验收](../evidence/continuous-collection-20261123/README.md)，采集能力已在新环境中重建并重新核验。

11 月 22 日旧环境的命名空间、数据卷实际目录和旧凭据此前已销毁；本轮再次清理上一代环境全部数据，重新生成数据卷、租户、管理员和安装凭据，没有恢复历史数据。旧环境清理记录见 [fresh-environment-20261122](../evidence/fresh-environment-20261122/README.md)，上一代全新安装证据见 [fresh-install-20261122](../evidence/fresh-install-20261122/README.md)。当前不采用保留历史数据重装。

## 11 月 23 日历史发布包

- 位置：`artifacts/current-release/arm64/`；Bundle ID：`ops-current-arm64`。
- 签名载荷：`sha256:c491eeaa41943aa10371d698d92f4d6394ea7bf1016bb74d7be5d0125757631e`。
- 36 项材料、108 个已验证文件，已核验内容 6,977,112,580 字节；包含镜像、安装工具、Chart、标准配方/策略、SBOM、对应源码与许可证、受限 KSM、日志采集器及其源码、采集 Chart。
- Linux ARM64 安装工具随包；同源 macOS 工具为 `artifacts/current-release/tools/opsctl`。独立信任公钥、私钥、口令与恢复材料位于仓库外。
- 源码起点为 `abd51ba319b08a39c854ce49a1190e91fac0668c`，包含尚未提交的工作区发布修复；包内 `source-binding.json` 绑定实际源文件，不能将起点提交视为全部构建源码。
- 旧载荷已移除；仅维护这一套发布流程和当前包，不单独维护开发安装包。失败记录和历史证据保留，不是可安装的中间版本。

## 全新安装验收（2026-11-23 晚间轮）

初始化前只读检查返回 `CLEAN`，正式初始化入口自动执行同一检查；六组上一代宿主数据卷目录与旧私有材料删除留证后才开始。空镜像缓存导入九个启用镜像，以 `Never` 拉取策略完成依赖、bootstrap API、业务三个正式阶段；离线安装入口同时要求内部 DNS 正向与公网出口阻断探测成功。

数据库初始化前没有平台业务表；迁移至 76 后、首次租户创建前，租户、审计、告警与故障均为零。OpenBao 初始未初始化，归档初始无 bucket。新命名空间及全部六组卷（含采集队列卷）身份与旧环境均不同；新租户、新管理员独立创建，旧身份不存在。对运行中环境重复初始化返回 `RESIDUAL`，原命名空间身份保持不变。

原生管理员改密、MFA 登记、真实 Chrome 页面登录、认证业务读取（总览、实时资源、发现、事件、能力）通过。原生连续采集重建并重新核验：真实测试容器采集资格（四类指标、原始日志逐字匹配、采样时间推进、容器身份与命名空间隔离、无凭据拒绝）、平台四类指标趋势真实行（`sourceDegraded=false`、`graphReady=true`）、Worker 持久日志查询真实样本。标准九类 Kubernetes 诊断配方逐项签名发布和激活。

归档 TLS、版本控制、365 天 COMPLIANCE 对象锁核验通过；并按"认证回读 → 独立核对"完成故障证据归档验证：临时集群作用域授权读取归档证据，独立核验精确对象版本、密文摘要与 COMPLIANCE 保留期，读取后立即撤销临时授权。最终运行清单为 12 个就绪 Pod、11 个 Service、6 个 Delete 策略卷，测试容器验收后删除，API 与两个 Worker 在业务阶段切换时各一次数据库暂不可用的启动重试，计数如实保留且此后未再增长。

## 11 月 23 日历史验收边界

- **模型待配置**，助手问答与模型调查未验收；调查能力为 configured-awaiting-successful-job，两条规则关联事件的 RCA 保持 unresolved 直至模型作业成功。
- 持续指标/日志限本机一个节点、`ops-system` 命名空间。图采集为 `kube-system`、`ops-system`；日志采集器具有只读 Pod/Namespace 集群元数据权限，文件过滤不等于元数据权限隔离。队列有上限，机器重启手工解封前有中断；不宣称数据完整覆盖、严格一次投递或整个平台全部业务验收通过。
- **AMD64 完整当前包尚未齐备，原生安装验收延期**；不宣称双架构交付完成。
- 本机固定 kube-router 镜像使用上游实验性 nftables 后端；不代表生产网络兼容性或长期稳定性通过。
- 本机 local-path 存储的临时建卷 helper 使用已经导入的固定 PostgreSQL 镜像、`imagePullPolicy: Never`，避免额外拉取默认 busybox；集群插件重置后需重新核对该前置。
- 本次依赖 OrbStack 内置 Kubernetes；没有验收无 Kubernetes 的部署。
- KubeVirt/CDI 按 ADR-0008 继续延期、禁用、未验证；根目录 00～10 正式文档未修改。

## 11 月 23 日历史访问方式

站点来源为 `https://localhost:30443`。本机 IPv4 localhost NodePort TLS 连接存在重置，浏览器验收使用临时 IPv6 Service 转发，没有新增常驻代理。访问前在终端保持：

```sh
kubectl --context orbstack -n ops-system port-forward --address ::1 svc/ops-web 30443:8443
```

访问 `https://localhost:30443`，账号 `ops-admin`；口令文件为 `/Users/mssc/.local/share/ops-platform/current-release-20261123/administrator-password`，站点 CA 为同目录 `web-ca.pem`。MFA 恢复码和其他私有材料保存在该受限目录，不进入发布包或公开证据。

2026-11-20 保留数据重装仅作为 [历史证据](../evidence/current-release-20261120/acceptance-summary.json) 保存，不再作为当前重装方式。
