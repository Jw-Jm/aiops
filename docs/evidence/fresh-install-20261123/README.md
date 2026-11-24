# ARM64 全新离线安装验收（2026-11-23）

结论：当前唯一 ARM64 签名包完成全新空环境离线安装验收，并首次配置且验证了原生连续采集；模型待配置。完整摘要见 [acceptance-summary.json](acceptance-summary.json)。

本轮从 `CLEAN` 开始：[六组旧数据卷](old-data-removal.json)与旧私有材料删除留证，数据库、OpenBao、归档先核验空白状态（[库](database-before-initialization.json)/[Bao](openbao-before-initialization.json)/[归档](archive-before-initialization.json)），随后创建新命名空间、新租户与新管理员身份，六组新卷全部新建且回收策略 Delete。正式入口重复初始化拒绝（[拦截记录](repeat-initialization-refused.json)）。参见 [全新安装验收](fresh-install-acceptance.json)、[卷身份](new-storage-identities.json)。

[签名载荷](bundle-verification.json)（payloadDigest `sha256:c491eeaa…`，108 个文件）、[源码绑定](source-binding-verification.json)、[断网空缓存重建](offline-rebuild.json)、[空镜像缓存](empty-cache.json)、[镜像清单](image-inventory.json)与 [Go 检查](fresh-release-tests.log) 留证；dependencies → bootstrap-api → business 三个正式安装阶段（[1](install-dependencies.json)/[2](install-bootstrap-api.json)/[3](install-business.json)）及 [九项签名配方激活回执](business-initialization-complete.json) 均通过。离线安装内置门禁核验内部 DNS 连通与公网出口拒绝；所有业务镜像 `imagePullPolicy=Never`。

本轮新增已验证的原生连续采集：[采集源资格](native-source-qualification.json)、[真实测试容器采集资格](native-canary-source-qualification.json)（四类指标、原始日志逐字匹配、采样时间推进、容器身份与命名空间隔离、无凭据拒绝）；平台侧[四类指标趋势真实行](platform-metrics-acceptance.json)（`sourceDegraded=false`、`graphReady=true`）与 [Worker 持久日志查询](final-live-log-result.json) 完成。

终验：[认证业务读取](final-native-business.json)、[实际页面登录](browser-acceptance.json) 与 [截图](arm64-browser.png)、[归档对象锁](final-retained-archive.json)（TLS、版本化、COMPLIANCE 365 天）。故障证据归档按"认证回读 → 独立核对"完成：[临时集群作用域授权](clean-rca-cluster-read-grant-121412.json)读取 [归档证据](fault-archive-read.json)，[独立核验](fault-exact-object-retention.json) 精确对象版本、密文摘要与 COMPLIANCE 保留期（至 2027-11-24），读取后[立即撤销](clean-rca-cluster-read-revoked-121412.json)。最终 [运行清单](final-runtime.json) 为 12 个就绪 Pod、11 个 Service、六组 Delete 策略卷（含采集队列卷），测试容器验收后删除，API 与两个 Worker 在业务阶段切换时各一次数据库暂不可用的启动重试，计数如实保留且此后未再增长。

仍有明确缺口：模型助手与模型调查未验收（调查为 configured-awaiting-successful-job，两条规则关联事件的 RCA 保持 unresolved 直至模型作业成功）；AMD64 当前完整包未齐、原生安装验收延期；当前依赖 OrbStack 内置 Kubernetes，未验证无 Kubernetes 部署；实验性 nftables 网络后端不代表生产资格；KubeVirt/CDI 继续延期（ADR-0008）。

私钥、密码、MFA 恢复码和会话均在仓库外。这里只保留公开输入身份、摘要和验收结果。
