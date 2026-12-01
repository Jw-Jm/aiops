# 页面接入来源运行条件

此功能随统一发布包交付，不需要为每个来源重新安装。当前源码验证不等于主环境已升级。

安装环境需一次性配置 `managedSources.transitKey`、`managedSources.allowedCIDRs` 和 `managedSources.allowedPorts`。网络范围须为明确的私网网段，不能使用全网出口。Chart 将来源出口授予现有 API/Worker，Worker 明文工作目录使用内存卷，不增加服务。未配置独立 Transit key 时，凭据写入明确返回不可用，不回退 MFA、模型或通知密钥。

发行/安装准备阶段创建专用、不可导出的 aes256-gcm96 Transit key，禁止 plaintext backup；随后在已有 OpenBao 配置过程中携带 `opsctl openbao configure --source-key <专用名称>`。既有 MFA、通知权限仍须携带对应原参数，以便精确校验既有角色，而非覆盖未知授权。`openbao status` 携带同样参数检查。引导用恢复文件、信任 CA 和 resolved profile 继续留在仓库外；不要把 root token 或解封材料写入业务值。该准备不改变既有自动解封方案，也无需在每次 Worker 或业务环境重启后重新提交来源凭据。

通过原生管理员账号，在来源页选择集群，登记来源范围后直接填写 HTTPS 地址、CA 和认证材料。保存前检查连接；保存后分别查看凭据生效、只读权限、采集观测和查询准入。编辑地址/凭据即轮换密封材料，不需要手改 Secret 或运行文件。单独修改凭据引用不会提供新材料，来源会保持停止，直至在页面提交与新引用对应的材料。凭据不会回显，重新配置需重新输入所需材料。

- Kubernetes：CA 必填，地址返回的真实 kube-system UID 须匹配登记集群；声明明确 namespace、已有 Lease 名称和所在 namespace。凭据必须具备 core 资源读取权限及限定 Lease 协调权限，不能含业务写入权限。同一租户/集群不能由新材料接管另一活动采集器。
- VictoriaMetrics / VictoriaLogs：可用 Basic 或 Bearer。通用标签适配需要 `tenant=<本租户UUID>`、cluster、namespace、uid 隔离；其他后端租户模型不能靠连接成功获得准入。Worker 从实际观测且仍有效的 Pod UID 选择正例，验证现有固定模板和越权拒绝；空数据、错误标签、未知 UID 保持未验证。使用既有原生采集标记的来源仍受其专用验证器约束。此操作不自动准入任意分析模板。
- DeepFlow：Bearer、控制器 HTTPS 地址、Domain UUID、一个明确组织和 namespace 范围；同集群 Kubernetes 来源先通过实际核验。L7 与任意分析能力仍需各自准入。
- Redfish：Basic、单集群硬件范围。用真实库存身份完成后续只读验证；缺硬件不能宣称 live 通过。
- IPMI、SMART、对象存储、模型等类型继续使用对应专用流程；登记不会凭空建立尚未实现的动态采集器。

未准入的 managed Kubernetes 在纳入运行候选前被单独排除，不能拖停其他健康来源；对应 DeepFlow 依赖不可用时也不纳入。材料丢失、范围扩大、凭据引用未供材时写入负面观测，不回退旧材料。停用后旧采集器退出，再清理其明文临时材料；重启从 SQL 密封材料恢复，重新验证权限和实际采集，不把旧数据库回执冒充新一轮运行结果。

本批的实际 Kubernetes、OpenBao 与 Worker 证据和明确的协议夹具边界见 `docs/evidence/resource-service-closure-20261201/`。外部 Redfish / DeepFlow / VictoriaLogs 实际后端和页面像素比对未由协议测试替代。AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备继续延期。
