# 标准 Kubernetes/containerd 离线安装

2026-11-30 更新：当前 `1.1.0` 流程使用原生人员认证、集群许可和 OpenBao 静态自动解封；下方命令已同步这三项要求。本轮 ARM64 候选验证见[连续推进证据](../evidence/project-continuation-20261129/README.md)，其进行中项目不能视为通过。正式当前包仍以[发行记录](../release/current-release.md)为准；历史 2026-10-08 OIDC/Shamir 证据不替代当前验收。

本入口面向已有 Kubernetes 集群，不依赖 OrbStack、kind 或 Docker。采用非虚拟化 core、节点本地 OCI 导入和正式三阶段初始化。当前实际受测版本、架构和 Bundle 身份以[本轮证据](../evidence/generic-k8s-offline-20261008/task-ledger.json)为准；未完成的门禁不能由本文档代替。

## 目标与安装机条件

- 已有可访问的 kubeconfig/context；所有节点为 Ready 的同架构 Linux/containerd，具有稳定名称、UID 及底层 systemUUID/provider ID；同一 UID 下的强身份冲突会拒绝采集，不以名称覆盖历史。Bundle 必须为相同架构的独立制包，不能将 arm64 包用于 amd64 节点。CRI-O、混合架构、内部 Registry 分发当前明确不支持。
- 集群 DNS、可执行 NetworkPolicy 的 CNI、持久 StorageClass/存储后端以及 ServiceAccount TokenReview 可用。安装器不会创建 Kubernetes 控制面、CNI、CSI，也不接管已有业务依赖。节点/存储/CNI 是目标环境前置，不能因模板存在就记录通过。
- 管理机持有可信 `opsctl`、兼容目标 API 的 `kubectl`、Helm 3，以及经独立信任验签的本地 Bundle/源材料。节点上具有 kubeconfig 的最小读取权限、目标 containerd Unix socket 管理权限及匹配其 snapshotter 的 `ctr`。准备阶段将工具及物料带到目标，安装阶段不下载语言模块、Chart、镜像或证书。
- 私有输入、信任公钥和恢复材料放在仓库及 Bundle 外的受控位置。模型服务为显式内网前置，权重不在包中；缺模型/身份/tenant/policy/source scope 时不能暗中开启宽权限。Ollama 推理和性能用户豁免不等于正式模型能力通过。

生产 HA、灾备及发行版生产资格仍受既有门禁约束。当前 development Profile 已支持静态自动解封；改变发行版不自动构成生产资格通过。

ARM64 与 x86_64 使用同一安装流程，Kubernetes/Go 中 x86_64 的架构名为 `amd64`。分别交叉构建 Linux 的 opsctl、API、Worker 和 migration 工具，并分别准备当前锁定版本的第三方 OCI manifest、原始许可证/notice、SBOM、依赖闭包和对应源码。HolmesGPT 的 Python/native 依赖也必须按目标架构闭包准入；不能只给 Bundle 改 architecture 或复用 ARM64 的叶子 digest。本轮 ARM64 实装与双架构编译/准入状态分别见证据，尚未准入的 amd64 第三方包和没有真实目标的 amd64 部署继续明确未验证。节点混合架构仍拒绝。

## 1. 验签并准备当前目标 Profile

安装机与每个节点均用独立渠道取得的公钥验签，不能信任包内自带的公钥：

```sh
opsctl bundle verify --manifest /media/core/bundle.lock.json \
  --signature /media/core/bundle.lock.sig \
  --payload /media/core/payload.tar.zst --key /trust/bundle-trust.pem
```

当前统一发布包已包含匹配 Linux ARM64 的 `opsctl` 和对应安装源码。核对工具二进制与该包认证清单中的 SHA256 后再操作，不另行维护开发或中间工具安装包。

Darwin ARM64 管理机可使用同一发行材料的 `tools/opsctl` 附件。先用包外独立取得的信任公钥核验附件清单，再核对实际二进制摘要与 `binaryDigest`、`sourceMaterialDigest` 与已验签包内 `opsctl-source` 摘要，以及 `payloadDigest` 与当前包一致：

```sh
openssl pkeyutl -verify -rawin -pubin -inkey /trust/bundle-trust.pem \
  -in /materials/tools/management-tool.json -sigfile /materials/tools/management-tool.sig
openssl dgst -sha256 /materials/tools/opsctl
```

该附件是同一发行版的管理机工具，不冒充 Linux 节点二进制。`sourceCommit` 为开发起点时，必须同时核对逐文件冻结源码绑定，不能把起点提交当作全部构建输入。

按已验签文件清单展开物料及 `opsctl-source` 对应的安装源材料。`INSTALLER_SOURCE` 表示该解包目录，包含 Catalog、模板和 forward-only migrations；它不需要 `.git`、Git、Go、Python 包管理器或在线模块仓库。运行 OpenBao 初始化时在该源材料根目录中执行，以维持明确的私有恢复材料排除边界。

从签名材料提供的 Catalog/模板发现真实目标；模板可以先由操作者明确配置实际 namespace、端点和组件模式，不可直接作为 resolved Profile 安装：

```sh
opsctl profile detect --context target-k8s \
  --catalog /materials/installer-source/bundle/component-catalog.yaml \
  -f /secure/operator-template.yaml -o /secure/detected.yaml
opsctl profile resolve --catalog /materials/installer-source/bundle/component-catalog.yaml \
  -f /secure/detected.yaml -o /secure/resolved.yaml
```

无 `-f` 时，非 OrbStack 目标选择 `kubernetes-containerd.yaml` 模板；这是安装输入起点，模型占位端点必须显式替换。resolve 检查实际 kube-system UID、Server 版本、节点运行时和 StorageClass；`imageImporter` 必须为 `containerd_ctr`。不通过修改 `installable`、candidate 状态或版本锁绕过准入。

所有 bundled Service endpoint 与业务 values 必须使用本次选择的 namespace，来源范围中的 cluster/Pod/Node UID 必须重新发现。操作者可在模板的 `kubernetes.storageClass` 明确选择非默认类；未指定时使用发现的默认类，无默认且未指定则明确失败。resolve 核对该类实际存在及 provisioner，安装器会把它写入 PostgreSQL/OpenBao/SeaweedFS 和 Victoria 持久卷模板，不依赖其他环境的默认类。

当前原生认证包不携带 Keycloak。操作者在模板中明确设置 `components.keycloak.mode: disabled`，并注明原生认证原因；业务输入的 `humanAuth.mode` 同时为 `native`。不要直接使用历史 OIDC 模板的身份组件模式。

同一真实 `kube-system` UID 使用同一集群许可。将包外授权文件通过 `--license-file` 交给环境 bootstrap 和三个安装阶段；授权签发私钥不进入客户环境。详见[授权及恢复操作](../release/cluster-license-operations.md)。

## 2. 在每个节点执行本地导入

先通过管理机读取节点名称、UID、runtime/架构，并由节点管理员确认本地 CRI socket 和 snapshotter。将同一包、resolved Profile、独立公钥及锁定 Linux 安装工具带至每个节点。示例中的名称、UID、socket、snapshotter 必须替换为该节点的实际值：

```sh
sudo opsctl bundle import --profile /secure/resolved.yaml \
  --bundle /media/core --key /trust/bundle-trust.pem \
  --node-name actual-node --node-uid ACTUAL_NODE_UID \
  --containerd-address /run/containerd/containerd.sock --snapshotter overlayfs
```

命令先完整验签及验证 OCI 闭包，然后证明所选 socket 见到该节点当前运行的 Kubernetes container ID，才执行 `ctr --namespace k8s.io images import`。精确仓库引用、target digest、完整内容及解包状态均需通过。不会调用 SSH、`kubectl exec` 或 pull，不自动从其他运行时复制镜像，也不接受只有 tag 的替代。

多节点逐个执行，包含控制面节点。等待 kubelet image inventory 刷新后开始安装；若默认 inventory 上限截断了所需引用，应由集群管理员调整 kubelet `nodeStatusMaxImages` 并重新检查，不能关闭安装检查。所有节点都必须包含选定镜像，不以某个节点成功代替其他节点。

## 3. 正式 bootstrap 与 dependencies 阶段

准备外部 `environment.json`、依赖 Secret、独立公共 CA、Archive IAM 和完整 `installation-business-values/v1`。它们的字段、输入检查和详细顺序沿用[当前初始化 Runbook](pre-sp07-current-bootstrap.md)，不使用测试 seed 或业务表直写。

```sh
opsctl bootstrap environment --config /secure/environment.json \
  --secrets-file /secure/dependency-secrets.json \
  --bundle /media/core --key /trust/bundle-trust.pem \
  --license-file /secure/cluster.lic
opsctl bootstrap victoria-trust --profile /secure/resolved.yaml \
  --business-values /secure/business-values.json --secrets-file /secure/victoria-private.json
opsctl install --profile core --resolved /secure/resolved.yaml \
  --bundle /media/core --key /trust/bundle-trust.pem \
  --license-file /secure/cluster.lic \
  --auto-unseal-backup /secure/openbao-static-backup.json \
  --business-values /secure/business-values.json --stage dependencies --offline
```

安装机仅需 Kubernetes/Helm 访问，不需节点 socket。报告 `imageOperation=verify-preloaded-all-nodes-no-pull`，`verified` 列出检查的物料，`verifiedNodes` 记录节点名称/UID，`imported` 不冒充管理机实际执行了导入。任一节点缺少精确引用、UID/集合变化、未 Ready、架构或 runtime 不符时在部署前失败。后续 Pod 仍采用 `imagePullPolicy: Never`，缓存丢失也不回退访问 registry。

安装器先应用精确策略并验证内部 DNS 正向/公网拒绝，再启动签名依赖。CNI 不执行策略会明确失败。fresh dependencies 拒绝接管已有 release；失败保留已创建资源和数据，按错误 checkpoint 修复，不自动删除 namespace/PVC。

## 4. 初始化身份、数据库、归档与业务

按当前正式流程完成下列顺序，所有密钥及实际口令均在外部私有文件：

1. OpenBao `init → configure --investigation-signing`；静态密封模式初始化后自动解封，正常启动不调用 `unseal`，recovery 分片也不能作为手工解封分片。保存包外恢复材料及静态密钥备份。在安装 Profile 的独立观测副本上 configure，安装用 Profile 不变。
2. bootstrap 身份完成数据库角色初始迁移，正式 `bootstrap database-logins` 创建独立 migration/API/Worker LOGIN，受限 migration 身份完成其余 forward-only 迁移。
3. 正式 `bootstrap archive-iam/archive-bucket` 建立四职责凭据、TLS、版本化 COMPLIANCE 365 天归档。必须在业务激活前完成实际 `archive-bucket` 初始化，IAM 文件生成不能替代归档桶创建。当前原生认证不运行 `bootstrap oidc-realm` 或部署身份服务器。
4. 注册实际 workload identity、公共 CA、Context 签名和 source credentials 的最小 Secret 投影，通过 `bootstrap graph-leases` 创建本次 Graph Lease。
5. `install --stage bootstrap-api --license-file /secure/cluster.lic` 启动初始化 API；通过正式 `bootstrap first-tenant-native` 初始化租户和管理员，完成改密/MFA，并通过 API/Registry 发布激活 Cluster、Source、RoleBinding、签名 Policy/Recipe/Tool，取得实际来源 scope 证明。管理员和 operator 角色分别授权。
6. 原生会话文件与正式 source IDs 输入 `install --stage business --license-file /secure/cluster.lic --registration-token-file ... --offline`，启动两个 Worker 及显式配置的业务能力。模型待配置时保持相应能力待配置，不启动模型运行服务；已配置模型仍需独立准入和实际调用验收。调查网络只允许声明端点及标准 MCP，禁止 investigator 直连数据库/事实源。

两次业务阶段使用同一签名 Bundle、Profile、namespace/installation UID 和业务配置，checkpoint 不能手工改写。模型可用性检查只访问固定 `/models`，不会替代实模型调查或用户豁免的验收。

## 残留与全新重装

先运行 `opsctl environment check --context target-k8s --namespace 实际命名空间`。只有 `CLEAN` 才能直接初始化；`RESIDUAL` 不等于允许接管。明确重装时，向正式环境 bootstrap 提供 `--reset-existing`、精确旧 namespace UID、旧 installation ID，以及新签名包和同集群许可。入口先验包和授权，再核对归属并清理，重新生成账户、业务数据和静态密钥，不恢复旧历史。

当前清理仅支持实际 provisioner 为 `rancher.io/local-path`、路径根为 `/var/lib/rancher/k3s/storage` 或 `/var/local-path-provisioner` 的受管本地卷；存储类名称本身不作为来源证明。外部 CSI、共享/未知路径、未绑定或归属不符的卷继续拒绝。初始化失败后修复同次 checkpoint 的恢复，与清空数据的全新重装是两种明确操作。

## 5. 必要验收和维护

必要冒烟包含真实身份、Tenant/Source、原生资源/Graph、Finding/Evidence、归档 digest/version、角色撤权拒绝与恢复，以及正式 Job 创建/取消、Ledger/Audit、持久 SSE/cursor。记录当前 runtime digest、节点/namespace UID、命令、退出码和失败修复；Pod Ready 不替代业务通过。模型与性能豁免如实单列。

新节点、节点重建、runtime/snapshotter 更换或缓存清理后，先按新 UID 重新执行本地导入并复核，禁止把旧 UID 的证明自动绑定新节点。OpenBao 重启 sealed 时使用该安装原恢复材料解封，不能重新 init。保留、Legal Hold、历史 Transit key 与原对象版本约束继续有效。

SP07 的首次启动在原生 OpenBao PKI/SSH 初始化和 Host Onboarding 完成后进行。在原 SP04–06 的已注册业务配置上添加完整 `sp07`，于 `--stage business` 明确提供 `--initialize-commands`。安装器仍核对同一 Bundle、Profile、namespace UID、已记录资源 UID 与原 SP04–06 配置，并将完整的新输入 digest 写入独立的 `ops-command-initialization-checkpoint`；后续改变该 intent 或接管其他来源的 checkpoint 均被拒绝。不带该选项时，原有完整配置绑定保持严格。此入口只负责首次启动，不是已运行 SP07 的升级入口。实际 CommandExecution/Runner Job 生命周期需要另行验证。

安装器不部署尚未准入的 DeepFlow、KubeVirt/CDI 或 PyRCA。生产门禁分别按其授权和准入完成。

### 模型接口延后配置

当模型服务器尚未就绪时，可显式设置 `sp06.modelState: pending`，保留 SP06 的 tenant、gateway、policy、identity 与 budget 配置，且省略 `model`、`modelCIDRs`、`modelPort`、`modelKeySecret` 和 `modelNetworkMode`。没有 `modelState: pending` 的配置仍必须提供完整模型输入；该状态不放宽其余来源、租户、身份和 Bundle 准入。

此状态下，三个安装阶段仍可渲染，API/Worker 的 SP06 gateway 配置及 SP07 保留；调查器 Deployment 和模型运行配置不会生成，模型出口为空，也不查询模型密钥。安装报告标记 `modelStatus: PENDING_NOT_CONFIGURED_NOT_VERIFIED`，不运行模型连通性探针，不代表 SP06 实际调查验收通过。安装值会显式清空 Chart 的模型默认值，不能填入环回或其他占位地址。

依赖/API 引导回执仍绑定原始安装配置。模型就绪后的配置变化不得绕过此绑定；后续模型激活需独立处理配置变更、策略更新与真实模型验证，不能直接复用待配置状态的旧回执来宣称调查器已验收。

## 当前独立 namespace 的 release 干净重装

使用已签名、独立验签的安装器执行 `opsctl cleanup --profile <原冻结 resolved> --business-values <已注册并激活的 business values> --bundle <当前已安装 Bundle> --key <独立信任公钥>`，默认只读输出计划。确认调查和命令已终止后，在同一命令加 `--apply` 执行本次安装的固定 release 清理；不接受任意 release 或 namespace 参数。清理验证原 Bundle 的签名、完整 payload 和逐文件摘要，以及 namespace UID、installation ID、阶段回执绑定、实际 Helm 归属、明确配置的 SP07 外部 namespace 凭据范围与 PVC/PV Retain 绑定。清理旧发行物的认证不赋予其当前运行准入；导入及安装仍要求当前合格目录。

清理顺序先平台消费者，再当前 bundled 依赖，保留外部 Metrics、namespace、bootstrap/运行凭据、Graph Lease、数据库内容和受保护归档。只有本次三个阶段回执使用 UID/resourceVersion 前置条件删除；不修改回执摘要以迁就新的 Bundle。同一 namespace 重新执行新签名包的 `dependencies`、`bootstrap-api`、`business` 阶段，复用保留的真实数据库、身份、归档及正式来源配置，不重复空库迁移断言、首租户创建、OpenBao init 或归档桶创建。SP07 业务阶段仍需明确 `--initialize-commands`、新鲜实际注册令牌及原冻结业务范围。记录重装前后 PVC/PV、namespace、Graph Lease 和数据身份，复测图、调查、归档及执行；仅新 namespace 首装不能代替同一 release 的干净重装。
