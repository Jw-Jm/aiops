2026-11-06 在 `ops-current` 部署 `406159e54397bc635652d44aba1a34b2b1a9467d`。API 与 Worker 在远程主机离线构建并按镜像摘要部署，Web 由该提交的发布目录提供。该提交已同步到 GitHub 和远程源码仓库。

`ops.admin` 持有独立的平台管理员和集群级运维授权。Web 默认按集群授权，namespace 限制位于高级选项。“管理员兼运维”复用两次独立的授权验证和审计。命令执行保持禁用。浏览器授权表单检查见 [ui.json](ui.json)。

Kubernetes、VictoriaMetrics 和 VictoriaLogs 的来源均更新到修订 2，覆盖部署时清点的全部 31 个 namespace。新增 namespace 需要刷新来源清单及采集配置。Worker 每种资源使用一个集群监听，并按来源清单过滤对象。PVC 和节点诊断规则沿用已签名版本，在当前集群启用。

从实际入口读取了 `kube-system` 和 `ops-current` 的 Pod，以及集群级 Node 和 PV。外部集群请求返回 403。平台 API 返回 CoreDNS 的 CPU、内存、重启和阶段四类指标，每类 4 个数据点，覆盖标记为 partial。API Server 日志样本与原生日志原文及容器身份吻合。[原生采集检查](qualification.json) · [入口检查](smoke.json)

本次核心发布验收仍待收口。主机磁盘写入延迟造成资源图查询间歇性返回 503。既有故障详情及时间线可以读取，修订 1 的证据在来源更新后被当前修订校验拒绝。归档内容保留在原存储，`current` 已验收指针仍记录上一份验收通过的发布。完整 HTTP 测试还包含一项原有的冻结故障链 namespace 检查失败，在基线 `cb9e400` 上复现。
