# ARM64 持续采集与故障链验证

2026-11-23，本机 OrbStack 单节点 orbstack、ops-system 命名空间。此次是在 11 月 22 日全新安装基础上的配置扩展，不是重装；没有修改原始安装 checkpoint，也没有将旧包的全新安装证明套用到新包。当前包的全新环境、公网出口阻断、空镜像缓存三阶段安装仍未执行，不能宣称新版完整离线安装验收通过。

## 已完成

- 四类原生 Pod 指标持续入库：CPU、内存、重启与阶段；对比 Kubernetes 原生身份和数值、存储采样时间前进。日志原文、原始时间、Pod/Namespace UID 与容器身份匹配；无认证返回 401，其他命名空间无采集样本。见 native-source-qualification.json。
- 平台四类趋势有真实行；当前 Worker 的持久日志查询完成且存在真实样本。日志结果保留 partial/覆盖不完整标记，没有将未知覆盖改为完整。见 platform-metrics-acceptance.json、final-log-query-completed.json、final-live-log-result.json。
- 可逆原生 readiness 故障产生 Finding、Incident 与确定性 RCA。合格 RCA 为 PROBABLE：一条独立支持事实，图新鲜、无缺失/来源降级；未降低至少两条独立事实才能 CONFIRMED 的规则。初次等待 CONFIRMED 的断言失败记录保留于本地证据，后续只按实际可能原因验收。
- 故障证据通过已认证平台归档路径读取，再独立以 TLS 核对精确对象版本、密文摘要与 COMPLIANCE 保留期。临时集群范围操作员权限撤销，原 kube-system/ops-system 范围恢复。见 fault-archive-read.json、fault-exact-object-retention.json、operator-scope-restored.json。
- 故障探针恢复 Ready 后，稍后因预设 1800 秒期限退出；此状态如实保留，随后删除探针。故障/审计记录保留，未作为残留工作负载删除。
- 暂停唯一受管指标采集 Deployment 时，VictoriaMetrics 仍 HTTP 200，但平台撤下过期持续采集能力；恢复后采样时间推进、八项能力重新生效。见 collector-pause-resume.json。
- API、Worker、opsctl 从包内同源输入断网、空缓存重建，与工作区参考字节一致。KSM 精确 Go1.24.6 工具链重建和模块匹配通过；未声称其本地重建字节与发布者相同。
- 新包独立信任验签和全部 108 文件验证通过；包内 Linux ARM64 opsctl 在本机原生 ARM64 无网络容器中实际运行完成验签。当前镜像通过已有 Helm 发布收敛，12 Pod/11 Service/6 PVC，容器均就绪；没有临时故障 Pod。
- 原生 Chrome 登录并截图通过。最终能力为 graphReady=true、sourceDegraded=false；scope_limited 仍如实展示权限范围。模型待配置不计为图来源降级。

## 唯一发布与边界

当前可安装目录只有 artifacts/current-release/arm64。旧载荷及旧安装二进制删除，历史签名锁、记录与失败证据保留为不可安装证据。没有单独的采集阶段安装包或开发安装包。精确摘要和数量见 acceptance-summary.json、single-current-bundle.json。

采集只覆盖本机一节点、一个命名空间；图采集明确覆盖 kube-system/ops-system。日志采集器具有只读 Pod/Namespace 集群元数据权限，过滤在打开文件前执行，不代表元数据权限隔离。队列有上限，重启手工解封前有中断，不宣称完整覆盖或严格一次投递。Docker 原生日志链接需要三个只读路径挂载。

模型待配置；AMD64 完整当前包与原生安装验收延期；KubeVirt/CDI 继续延期。仍依赖 OrbStack 内置 Kubernetes、本机实验性 nftables NetworkPolicy 与固定 local-path helper；无 Kubernetes 部署、生产网络兼容性未验收。

故障探针删除后，其旧日志查询在当前授权下读回曾返回 403；没有放宽重新鉴权。最终正向日志验证使用仍存在的 Worker、新建持久查询。故障归档独立读取通过。
