# ARM64 当前源码发布接续（2026-11-30）

本目录记录上轮中断后的新一轮验收，不改写旧失败记录。本轮 28 项限定门禁及独立复审已通过；唯一当前 ARM64 包已晋级至 `artifacts/current-release/arm64/`，旧 `f0eb2cf8…` 安装载荷已移除，仅保留历史元数据。没有维护另一套开发安装包。

本轮材料为 `sha256:3c5fab4e54d3312378aa8140a2a7c26d0e40ce8ececbaa936139bb6c75867599`，34 项材料、102 个签名载荷文件。当前 5634 个运行源码输入逐项核对匹配冻结源码 `sha256:cf24c7073a724f15387d1e000d61d59dc4cf74ccfdc6b1c9c17aabca31ed117b`。Linux ARM64 安装器与签名材料一致；Darwin ARM64 管理机附件断网重复构建一致并独立验签。旧管理机程序与首次重建的字节比较未通过，不声称复用该旧程序；本轮采用重新构建并签名的附件。

新目标为 `kind-ops-qualification-20261130`，真实集群 UID `3ddd98c1-45c4-4395-8041-5110c6bd028a`。节点 machine-id 在首次平台采集前固定；kubelet 服务证书与声明 CA 对齐。这是受管验收基础设施前置，没有放宽平台身份或 TLS 规则。公网 IPv4/IPv6 出口拒绝，平台镜像采用原生离线导入和 `Never` 拉取策略。

主环境 `orbstack/ops-system` 未清空、升级或替换镜像/配置/存储；本轮后段为恢复不可用引擎执行过 `orbctl start`，这导致基础设施和容器正常启动，不能声称主环境全程没有重启。全部许可、口令、TLS 私钥、解封备份和会话位于仓库外受限目录。前两轮停止目标及其 COMPLIANCE 对象不删除。模型保持待配置，不使用历史对话中的模型凭据。

## 执行入口与记录

验收脚本从仓库根目录运行，依赖 `services/investigator/.venv/bin/python`。安装器的正式阶段在包内认证源码解出的仓库外目录运行。

- 构建与绑定：`bundle-build.log`、`source-binding.json`、`candidate-native-bundle-verification.json`、`management-rebuild.json`、`management-tool-verification.json`。
- 目标与干净状态：`isolated-target.json`、`stable-machine-id-prerequisite.json`、`environment-before-bootstrap.json`。
- 四阶段：`run-install-stage.py` 的 `bootstrap`、`dependencies`、`bootstrap-api`、`business` 回执；每阶段退出码必须为零。
- 空库、空存储与自动解封：`database-before-initialization.json`、`database-before-tenant.json`、`archive-before-initialization.json`、`static-seal-initialization.json`。
- 业务、来源、权限与加密归档：相应 `verify-*` 驱动的实际结果，不以 Pod Ready 代替业务通过。
- 重启：`verify-owned-restarts.py`，分别替换 OpenBao Pod、滚动业务服务、重启本轮 kind 容器；每例完整业务恢复后观察五分钟。
- 证书跨期：`observe-certificate-lifetime.py`，至少九十分钟，每四秒调用能力与资源接口；保持原会话，不登录续命、不重启服务、不关闭 keepalive、不缩短 TTL。实际公开证书有效期、替换叶、HTTP 完整响应、Pod/卷/许可/密钥身份与覆盖证明保留。`runtime_passed_coverage_review_pending` 仍需缺口复核，不能直接晋级。
- 响应分类：`lifetime_response_rules.py` 先验证 HTTP、合同、API 就绪及租户/集群身份。正常授权范围导致的 `scope_limited partial` 可以健康；明确来源连续性缺口再与持久证明对齐。所有 503、401/403、未知状态、无原因 partial 均拒绝，不能凭时间碰巧重叠放行。八项拒绝自检见 `lifetime-response-rules.log`。

## 已完成与中断恢复

OpenBao Pod 替换、业务滚动重启、受管 kind 容器重启分别在 18.739、34.908、73.128 秒内观测到完整业务恢复，各自随后稳定观察约 302 秒。原许可、静态密钥、命名空间、节点和六组卷身份保持不变，原生会话继续有效，三例均无手工解封。

首次长时驱动在开始业务采样前，因合法叶证书没有可选 BasicConstraints 扩展而退出；原报告与驱动保存在 `attempt-01-lifetime-metadata/`。修正仅涉及公开证书元数据解析，不改变产品 TLS 验证。

随后继续执行时，于 2026-11-30 11:50 UTC 发现 OrbStack 进程及 Docker socket 不可用，尚未开始长时业务采样，见 `attempt-02-engine-unavailable/`。具体关闭时间没有观测，前次重启验收之后到这次恢复之间不能视为连续可用。恢复引擎后重新拒绝公网出口、登录建立窗口前会话、核对身份/真实来源/保护对象，见 `infrastructure-recovery.json`。恢复引擎后，观测到前两轮退休 kind 容器再次运行；原始 inspect 策略实际为 `on-failure`、最大重试 1 次，具体自动恢复触发未捕获，已逐一验证固定 CID/归属后重新停止并设为 `restart=no`，保护存储不动，见 `prior-targets-rehalted.json`。

有效连续窗口为 2026-11-30 11:53:39.720241 至 13:23:42.658870 UTC（北京时间 19:53 至 21:23），实际业务采样 5400.538 秒、1351 组/2702 个请求全部 HTTP 200，最大间隔 4.0134 秒以下；没有重新登录、服务重启或额外身份变化。原叶证书在窗口内到期，观测到两轮实际 API 叶证书更新。观察驱动及原分类规则摘要见 `observation-driver-binding.json`。

原 watch-only 判据阻断的快照陈旧样本及脚本保留在 `attempt-03-gap-qualification/`。独立复审后的 v2 标准分别核验三个真实来源 partial 和一个有界已发布快照陈旧状态；见 `lifetime-standard-v2.md`、`lifetime-qualification-v2.json`。144 条流级来源缺口仍保留 partial，不是 144 次独立事故，也不升级历史完整性。具体内部重建布尔当时未捕获，不冒称精确根因已证实。

三个原保护事实的原生解密、精确对象版本/密文及 COMPLIANCE 保留终验一致；最终只读归档快照有 964 个对象版本。本轮目标和前两轮目标均已停止并关闭自动重启，保护存储及仓库外身份留存，临时 awake guard 已退出。主环境原镜像、namespace、Pod、Service、PVC UID 与上下文均未替换，12 个 Pod 就绪；引擎恢复带来的重启如实记录。见 `target-retirement.json`、`main-after.json`。

最终签名/全部文件复验及单一载荷清点通过，见 `final-release-readiness.json`、`package-promotion.json`、`promoted-package-verification.json`。同源 Darwin 附件已同步至 `artifacts/current-release/tools/`。

## 本轮前置失败与修正

首次原生导入调用遗漏顶层 Linux 安装器文件，未进入镜像导入；补入与签名 `opsctl` 材料摘要一致的程序后重新执行。初始两次依赖阶段分别拒绝不在来源授权命名空间内的正向探针、缺失 Victoria TLS/认证 Secret。记录分别保存在 `attempt-01-dependencies/` 与 `attempt-02-dependencies/`。采用真实授权范围内的临时 Pod 和正式 `bootstrap victoria-trust` 入口补齐输入后重试；没有修改产品代码、跳过检查或覆盖旧失败结论。

AMD64 原生验收、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备继续延期。旧 40 项及宿主机重启、全量页面、全产品和生产放行不随本轮提升。本轮用户已改派由助手安排独立复审，现由只读复审智能体 `/root/arm64_release_review` 完成，限定 ARM64 门禁 PASS，见 `independent-review.json`。
