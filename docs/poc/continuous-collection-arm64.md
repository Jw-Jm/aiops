# ARM64 原生持续采集准入

2026-11-23。仅本机 OrbStack ARM64 单节点、ops-system 命名空间。Vlagent 复用锁定 VictoriaLogs 源码与原生 UID/CRI 时间保护补丁；kube-state-metrics 复用锁定官方 ARM64 二进制，重新封装 scratch，未分发原官方镜像中的 Debian 包。各自精确源码、依赖、原始许可证和镜像摘要由 Component Catalog 与 third_party/admission/collection-arm64 回执绑定。

原生 kubelet cAdvisor 未提供容器 CPU/内存序列。现有 Worker 镜像的受限模式只把原生 stats/summary 中的 Pod UID、容器 CPU 累计量、内存工作集及原始采样时间转成指标，TLS 验证、短期令牌逐次重读、节点只读权限均保留，不按 Pod 名拼接身份、不填造样本。它与 KSM 同 Pod，没有第三种采集镜像或新存储。现有 VictoriaMetrics 内置 scrape，现有 VictoriaLogs 接收原生日志。

真实四指标、连续存储时间前进、日志原文（只规范 Docker 行结束符用于独立对比）、Pod/命名空间 UID、容器身份、无认证 401、其他命名空间无采样均通过。平台四类趋势及持久日志查询生命周期通过。对应证据见 docs/evidence/continuous-collection-20261123。KSM 精确 Go1.24.6 工具链和模块 ZIP 在断网、空缓存容器内完成重建，依赖版本与发布者二进制一致；本地构建标志/VCS 元数据不同，未声称与发布者字节一致。

日志采集器只读挂载原生日志目录；Docker 的二层链接还需要 /var/lib/docker/containers 只读挂载。上游采集器读取本节点 Pod 和 Namespace 元数据需要集群级只读元数据权限，文件过滤在打开日志前限定目标命名空间并排除自身；这不等于没有跨命名空间元数据权限。根目录只读、禁提权、移除 capabilities，原始服务 TLS 私钥不投射给采集器；持久检查点和 1GB 队列使用独立受管卷。

实际采集/查询证明的是限定范围的持续新鲜水位，不代表完整覆盖或严格一次投递。队列满、长时间离线和采集前轮转可能丢数据；机器重启与手工解封之间的中断保留为缺口。模型待配置，AMD64 原生验收与虚拟化延期，未恢复 SP07。NetworkPolicy 依赖本机实验性 nftables 后端，不代表生产网络资格。
