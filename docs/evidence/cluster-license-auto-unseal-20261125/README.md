# ARM64 集群授权与自动解封验收

当前结论：**本方案 ARM64 本轮范围 40/40 项覆盖通过，D08 两项缺陷修复复审通过**。逐项结果与缺口见 [40 项验收清单](acceptance-summary.json)，文件摘要见 [证据索引](evidence-index.json)。R04 实际宿主机重启及五分钟复验已通过，D08 两项发现已完成整改与定向复审，本方案 ARM64 范围通过。

OpenBao Pod 重建约 16 秒、API/Worker/Web 滚动重启约 54 秒恢复；OrbStack 完整停启两轮分别约 41 秒、60 秒恢复完整业务，各轮连续观察五分钟，无新增非预期重启、人工解封或重复激活。重启后原保护对象回读、精确版本/密文摘要/保留期及新指标/日志样本核验通过。实际宿主机重启已完成，内核启动时间变化留证；启动后约 161 秒内已观测完整业务可用，再连续观察五分钟。详见 [R04 回执](host-reboot-verification.json)和[首次观测上界](host-reboot-initial-observation.json)。没有手工解封或重复激活，原安装/许可/密钥/账户/卷身份保持不变；启动重试计数如实保存。

本次工具修复仅改变 `opsctl` 及其对应源码：新载荷为 `sha256:f0eb2cf8d3e60688fde56fedd67e55e15dd9588e52a898445d9da6e50ac04dbb`，原运行验收载荷为 `sha256:f1870c692d8f1af9180face903f16c3012d6fea8770697014b7e5b0d99f0b720`。所有运行镜像、Chart 和另外 104 个载荷文件字节不变，因此保留安装、重启与原对象验证的原始回执，并按材料摘要复用；本次没有重跑整套主环境全新安装和宿主机重启。新工具另经竞态检测、原生 Linux ARM64 断网回归、真实非 UUID 许可恢复审计和新包原生验签验证。见[整改复验](d08-fix-verification.json)、[材料差异验证](d08-release-delta-verification.json)。原[D08 问题报告](d08-review.json)作为整改前历史保留，其中的 `d08-repro.go` 演示旧实现缺陷，不用作整改后审计路径的验证器。

唯一当前发布包为 `artifacts/current-release/arm64`，版本 `1.1.0`，载荷 `sha256:f0eb2cf8d3e60688fde56fedd67e55e15dd9588e52a898445d9da6e50ac04dbb`，36 项材料、108 文件、6,986,901,163 字节。当前目录保存经过筛选的公开原始回执；完整现场脚本、日志和诊断元数据在 `artifacts/current-release/license-acceptance/evidence`。客户授权文件、发行私钥、安装口令、会话、静态密钥及 recovery 材料不在公开证据中。

部署实际读取集群 `kube-system` UID。原有环境先按安装身份清理，六组旧卷实际目录与旧私有输入退役；目标重新判定 CLEAN 后，用最终包、原集群原许可证完成空缓存、空库、空归档的三阶段离线安装。新租户、账户、卷和自动解封密钥独立生成，对运行环境重复初始化明确拒绝。

临时第二实例复用同一授权，独立初始化数据库、账户和静态密钥，并用最终工具验证匹配备份恢复；该实例已清理，六组实际数据目录与私有输入退役。独立原生 ARM64 控制面上复测原许可证被拒绝，未创建平台安装命名空间；临时控制面、内部网络、私有数据和诊断二进制已清理。隔离 OpenBao 错误/缺失密钥及主动封存测试与客户当前安装分开记载，不把隔离测试冒充客户环境重装。

授权恢复使用原文件，实际提交租户绑定审计。删除授权、损坏授权时，业务拒绝、管理入口保留，OpenBao 不被主动密封，恢复不重建数据。Kubernetes ConfigMap 投射存在传播延迟，回执记录实际观测耗时。解析、防篡改、身份更换即时拒绝等合同测试与原生部署证据分别保留。

R04 浏览器截图显示授权有效和最新观测，保留权限范围限制产生的部分结果提示；历史截图中的连续性未验证和过期提示不代表当前截图状态。仍不据登录或授权有效宣称所有来源及全部观测结果健康。

业务入口为 **https://192.168.139.2:30443**，部署证书覆盖该地址，使用原生登录和独立固定证书信任完成浏览器验收，无临时转发。九条标准故障配方均已签名激活；四类指标与 Worker 日志通过真实平台查询。原加密证据固定具体对象版本、明文/密文摘要、Transit key version 和 COMPLIANCE 保留时间，恢复验证回读同一对象，不选择新对象替代。

正式重启回执分别记录恢复耗时、五分钟稳定观察、原集群/安装/静态密钥/许可证/业务身份。中断期间环境曾出现基础设施和容器重启，未纳入受控重启通过证据，也未重置历史计数。采集只记录真实样本推进，不补造停机空档，不声称严格一次投递或全量无缺失。

本机运行基线为 12 Pod、11 Service、6 PVC，包含连续采集组件，无新增常驻授权、解封或代理服务。仅维护当前可安装载荷；被淘汰候选只保留历史诊断元数据。测试 Fixture 的载荷属于合同测试输入，不是第二套客户发行包。

当前只验收 ARM64。AMD64 完整当前包及原生运行验收延期，模型待配置，KubeVirt/CDI 和既有延期能力保持原边界。本机实验性 nftables 网络后端及 local-path helper 是已记录的安装前置，不代表生产兼容性通过。依赖 OrbStack Kubernetes，未验收无 Kubernetes 部署。

操作入口见[运行手册](../../release/cluster-license-operations.md)，范围与最终通过条件见[完整方案](../../plans/cluster-license-and-auto-unseal-20261124.md)。发行方本地受限备份已验证，异机保管尚未验证。

## 本机复验脚本

[acceptance-scripts](acceptance-scripts) 保存本轮脚本副本。它们绑定本机 `orbstack` context、`ops-system` 及当前发行目录布局，从平台仓库根目录执行；需要当前签名包、`artifacts/current-release/license-acceptance` 中的非秘密运行输入，以及仓库外原安装私有材料。原始执行日志与生成回执仍写入该运行目录。换集群应重新执行标准申请和安装流程，不能复制本机身份或密钥。

`verify-restarts.py rolling` 滚动业务进程，`verify-restarts.py orbstack` 完整停启 OrbStack 两轮；每轮包含五分钟稳定观察。`identity-faults.py`、`license-management-faults.py`、`verify-bao-outage.py` 是受控故障测试，会暂时撤销身份读取权限、移除/损坏授权或停止 OpenBao，并在 finally 路径恢复；只在明确的本机验收窗口执行，不能作为日常健康探测。

`verify-native-business.py`、`check-platform-telemetry.py` 和 `check-final-live-log-query.py` 经实际 HTTPS 入口重新登录并读取真实业务；`verify-exact-fault-archive.py` 只针对已固定的归档版本和摘要进行 TLS 回读。依赖 Python 第三方库的脚本使用仓库已锁定环境：`mise exec -- uv run --offline --project services/investigator --locked python SCRIPT`；其他 Python 脚本使用 `mise exec -- python SCRIPT`。复验不需要重新签发产品授权或手工解封。
