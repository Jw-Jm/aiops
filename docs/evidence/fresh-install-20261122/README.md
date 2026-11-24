# ARM64 全新离线安装验收（2026-11-22）

结论：当前唯一 ARM64 签名包完成全新空环境基础安装验收，模型待配置。完整摘要见 [acceptance-summary.json](acceptance-summary.json)，当前使用说明见 [发布记录](../../release/current-release.md)。

本轮从 `CLEAN` 开始；数据库、OpenBao、归档均先核验空白状态，随后创建新租户、新管理员和五组新卷。没有恢复旧环境历史。正式入口重复初始化拒绝，并保持现有命名空间身份不变。参见 [新环境证明](fresh-install-acceptance.json)、[卷身份](new-storage-identities.json)、[重复拦截](repeat-initialization-refused.json)。

[签名载荷](final-bundle-verification.json)、[源码绑定](source-binding-verification.json)、[断网空缓存重建](offline-rebuild.json)、[Go 检查](fresh-release-tests.log)、[空镜像缓存](empty-cache.json)、三个正式安装阶段及九项签名配方激活均留证。离线安装内置门禁同时核验内部 DNS 连通、公网出口拒绝；所有业务镜像使用 Never。

[原生业务读取](final-native-business.json)、[实际页面登录](browser-acceptance.json) 与 [截图](arm64-browser.png)、[新归档对象锁](final-retained-archive.json) 通过。最终 [运行清单](final-runtime.json) 为 10 个就绪 Pod、9 个 Service，五组卷均为新建且回收策略为 Delete。API 和两个 Worker 在业务阶段切换时各有一次数据库暂不可用的启动重试，计数如实保留。

首次尝试的操作输入遗漏 Graph Lease 命名空间，导致 Worker 拒绝启动。纠正为 `kube-system` 与 `ops-system` 后，清理首次尝试数据和凭据，重新从空环境安装；没有改 checkpoint 或运行防护。失败身份与证据位置见 [失败记录](previous-failed-attempt.json)。旧环境销毁证明单独保留在 [清理记录](../fresh-environment-20261122/README.md)。

仍有明确缺口：持续指标/日志采集未配置，能力返回来源降级、graphReady=false；模型功能未验收；AMD64 当前完整包未齐、原生安装验收延期；KubeVirt/CDI 继续延期。当前依赖 OrbStack 内置 Kubernetes，未验证无 Kubernetes 部署；实验性 nftables 网络后端不代表生产资格。

私钥、密码、MFA 恢复码和会话均在仓库外。这里只保留公开输入身份、摘要和验收结果。已删除旧安装载荷及 2,376,968,672 字节与当前签名包重复的构建文件，历史失败和审计证据保留。
