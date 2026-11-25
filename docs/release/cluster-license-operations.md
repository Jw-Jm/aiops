# 集群授权与自动解封运行手册

适用当前 `1.1.0` 发布流程。发行包位置、摘要和实际通过范围以[当前发行记录](current-release.md)和[验收方案](../plans/cluster-license-and-auto-unseal-20261124.md)为准。授权、安装输入及密钥均在仓库外保管。

## 申请与签发

客户使用随包 `opsctl`，在目标集群生成公开申请文件：

```sh
opsctl license request --context CUSTOMER_CONTEXT --output /private/customer/cluster-request.json
```

申请只包含产品和真实 `kube-system` UID。发行方离线使用独立保管的 Ed25519 PKCS8 私钥签发：

```sh
opsctl license issue --request /private/issuer/cluster-request.json \
  --signing-key /private/issuer/license-signing-key.pem \
  --output /private/issuer/customer.lic
```

签发私钥必须位于 Git 仓库外、权限 0600；父目录使用 0700。工具在私钥同目录维护 `issued-licenses` 登记，同集群再次签发取回原始授权。备份时同时保管私钥、登记和原文件，并在独立设备核验备份可恢复。本机已验证受限本地副本，尚未验证异机保管。无需发行方 OpenBao 或常驻授权服务器。

客户侧核验：

```sh
opsctl license verify --context CUSTOMER_CONTEXT --file /private/customer/customer.lic
```

安装时将同一文件作为 `opsctl bootstrap environment` 的 `--license-file` 输入，同时提供 `--bundle` 与 `--key` 指定的独立发行验签公钥。安装器先验包、读真实集群身份并验授权，再决定是否允许清理。具体安装参数沿用当前发行包安装配置，不复制历史凭据或旧解析 Profile。

## 正常启动与全新重装

正常重启无需人工操作。保留原 Kubernetes Secret、OpenBao 数据卷和产品授权 ConfigMap，OpenBao 加载原静态密钥自动解封，API/Worker 校验真实集群身份和原许可证。页面直接使用部署时确定的 HTTPS 地址，无需端口转发。

首次接入应按客户证书策略信任站点 CA，或使用客户已有受信任证书；此信任配置随正常重启保留，不需重复解封或换码。本机浏览器验收采用精确证书 SPKI 固定信任，并独立使用站点 CA 验证 HTTPS；未以此宣称已修改本机系统全局信任库。

全新重装先只读判断 `CLEAN / RESIDUAL / UNKNOWN`。残留环境只能按确认的命名空间 UID、安装身份及实际数据目录清理；归属不明或共享资源停止。确认旧数据、旧凭据退役且重新检查为 CLEAN 后重新安装。同集群复用原许可证，重新生成账户、业务数据和静态密钥；不保留或恢复旧业务历史。删除并新建集群后必须重新申请许可证。

## 授权文件恢复

许可证缺失、损坏或集群身份不可确认时，业务入口受限，登录、安全、健康与授权状态入口保留；OpenBao 不因此被密封或重建。使用集群运维身份核对实际命名空间 UID 和 `ops.platform.io/installation-id` 标签。现有授权 ConfigMap 被替换时还须提供其当前 UID：

```sh
opsctl license restore --context CUSTOMER_CONTEXT --namespace ops-system \
  --namespace-uid EXPECTED_NAMESPACE_UID --installation-id EXPECTED_INSTALLATION_ID \
  --previous-license-uid EXPECTED_CONFIGMAP_UID \
  --file /private/customer/customer.lic \
  --audit-config /private/customer/license-audit-input.json
```

ConfigMap 完全缺失时省略 `--previous-license-uid`。审计配置位于仓库外、权限 0600，包含 `schemaVersion: license-audit-input/v1`、`databaseUrl` 和实际安装租户的 `tenantId`；数据库地址须对执行工具可达。不得将口令放入命令行或公开回执。租户须与受管 API 部署一致。

恢复审计的 `entityId` 使用真实集群 UUID，原 `licenseId` 按授权合同保留为字符串，不要求它是 UUID。

回执 `businessAudit=RECORDED` 表示真实事务已提交，并包含可查询的 `auditRecordId`。离线恢复省略审计输入，或业务审计暂不可用时，回执明确为 `PENDING_RECONCILIATION`，运维必须保管回执、恢复后补齐审计；不能把它当作审计完成。恢复不清理业务数据，不生成新许可证。

## 静态密钥恢复

正常自动解封使用 `ops-openbao-auto-unseal`，仅 OpenBao 挂载。每次新安装独立生成随机密钥，并先保存仓库外匹配备份。备份包含集群、安装身份、密钥 ID 和秘密，目录 0700、文件 0600。另行保管 OpenBao recovery 材料；recovery 分片不能替代静态密钥。

原数据尚在、Secret 丢失时，核对匹配的备份后执行：

```sh
opsctl openbao restore-seal --profile /private/customer/resolved-profile.yaml \
  --backup-file /private/customer/openbao-static-backup.json \
  --namespace-uid EXPECTED_NAMESPACE_UID --installation-id EXPECTED_INSTALLATION_ID
```

该入口只恢复或复用匹配密钥，不生成新密钥、不重置数据，也不自动重启。检查回执后，在运维窗口重建相应 OpenBao Pod并核验原生 `initialized=true, sealed=false`、业务及旧保护对象回读。缺失备份、错误密钥、安装身份不匹配必须停止。不得通过重新初始化或生成替代密钥尝试打开旧数据。

管理员主动封存属于维护动作，没有循环解封任务强行解除。恢复启动应由管理员明确发起；正常启动才执行静态自动解封。

## 保管边界与验收

客户部署材料不得包含发行方私钥。Kubernetes/宿主机最高管理权限属于静态密钥信任边界；本方案不防完整集群克隆，离线客户不能即时获知撤销。缺失静态密钥及有效备份时，旧加密数据不可恢复。

授权覆盖全部已交付功能，不绕过用户权限、MFA、模型配置和组件准入。当前 ARM64 实测，AMD64 原生验收延期，模型待配置，KubeVirt/CDI 继续延期。R04 实际宿主机重启及五分钟稳定观察已通过；用户指定助手已完成两项整改的定向复审，本方案 ARM64 范围通过。
