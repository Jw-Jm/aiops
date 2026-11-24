# 全新环境清理执行结果（2026-11-22）

用户明确允许永久销毁本机 `ops-system` 验收环境，包括尚受对象锁保护的归档底层存储。授权限定 namespace UID `f193f0b6-d3a7-467c-80ea-a4233c9448eb`、installation ID `7ed36257-267b-4b06-b4ac-6ff0a7de1ca9` 及清单中的 5 个卷；[授权记录](destruction-authorization.json) 绑定原清理计划摘要。原计划中的“等待确认”和对象锁阻断是执行前快照，不是当前状态。

## 已执行并验证

- 正式清理入口核验 Bundle、安装身份、资源归属及卷身份后，卸载本次安装的 5 个 Helm release，停止所有业务消费者。
- 逐卷核对 UID、PVC UID、命名空间与本地路径，使用 UID/resourceVersion 条件修改这 5 个卷的回收策略并删除 PVC，由存储控制器删除数据与 PV。归档底层卷同样在本次明确授权范围内。没有修改产品的 COMPLIANCE 策略，没有伪称对象锁到期或普通 S3 删除成功。
- 用临时只读宿主机挂载检查，独立确认 5 个原数据目录全部不存在；验证 Pod 已移除，清理辅助 Pod 也已退出。
- 使用 UID/resourceVersion 条件删除旧命名空间；旧 Secret、配置、账号数据库、权限及安装状态随本次清理退役。删除旧安装的仓库外凭据目录，包含原密码、MFA 恢复、会话、TLS/OpenBao 恢复材料和隔离验收数据库。旧公共安装输入移入证据区，不再作为活跃安装配置。
- 全新环境检查实际返回 **CLEAN**，没有关联残留。该检查也覆盖已删除 RoleBinding 后仍可能遗留在其他命名空间的 Helm Role。

## 保留范围及下一步

源码、唯一签名发布包、独立发布签名/验签密钥、验收记录和其他环境保留。CoreDNS 与网络策略控制器 Pod 身份未改变，临时调整的存储清理配置已恢复原值。

当前没有运行中的平台安装，旧访问地址与凭据已失效。**本次清理不代表新的 ARM64 全新安装已通过**；统一发布包仍需纳入新检查后重新构建，再以全新租户、凭据和存储执行安装。AMD64 原生安装与 KubeVirt/CDI 继续延期。

汇总见 [执行结果](reset-result.json)、[清理后检查](after-reset-check.json)、[物理存储核验](storage-removal-verification.json)、[凭据退役](credential-retirement.json) 和 [基础环境保留核验](preserved-environment-verification.json)。
