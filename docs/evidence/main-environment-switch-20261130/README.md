# 主环境切换到唯一 ARM64 新包

执行期：2026-11-30 至 2026-12-01（Asia/Shanghai）。目标限定为 `orbstack/ops-system`。同一集群的 `kube-system` UID 为 `b6fb49c6-61eb-450f-a1c4-a794958b5c62`；唯一包载荷 `sha256:3c5fab4e54d3312378aa8140a2a7c26d0e40ce8ececbaa936139bb6c75867599`，没有重建或另建安装包。

## 清理与全新初始化

用户明确授权永久销毁旧主环境的测试数据，包括 COMPLIANCE 保护归档及环境专属解密材料。`destruction-authorization.json` 限定六个旧卷及对应安装；发行方签发/发布签名材料、同集群许可证、三套已经退休的隔离验收目标不在删除范围。

`main-before.json`、`reset-plan.json` 和 `reset-execute.json` 绑定旧命名空间/安装身份及六组 PVC/PV UID、真实宿主路径。正式重置结果 CLEAN；`old-physical-data-removal.json` 为当时只读检查汇总。独立复审提出挂载映射缺口后，另执行 `old-directory-recheck.json`：明确标为新观测，保存 `/var/lib/rancher/k3s/storage` 到 `/storage` 的实际只读挂载、六个精确原路径、helper UID/归属、退出码 0、日志和 UID 条件删除回执；根挂载先验证可读/可遍历，原目录及悬空链接均不存在。`old-environment-retirement.json` 记录旧私有目录已删除、47 个旧运行容器已由运行时回收。旧归档 API 检查超时，未取得清理前的完整对象目录，不声称旧 bucket 为空，见 `archive-before-inspection-unavailable.json`。

新环境命名空间 UID `9b9ff789-9889-40df-ad6b-db36b2879db3`，安装 ID `db5f69f6-73a1-40ec-b370-c0317de04405`。数据库初始化前没有业务表；迁移至 80 后、创建首租户前，租户、审计、发现和事件均为零。新租户、新管理员、新归档凭据与新静态解封密钥独立生成，没有恢复旧业务历史。新 OpenBao 初始未初始化，新归档初始无 bucket。相同集群的原许可经验证后复用，不需要再签发。

## 安装与真实读取

`canonical-package-verification.json`、`authenticated-install-inputs.json` 绑定签名包、Linux 迁移器和包内源码/Chart；正式安装从仓库外认证解出的源码工作目录执行。四阶段回执为 `install-*-receipt.json`；镜像只使用已导入的签名固定材料，`Never` 拉取。主环境本轮没有重新设置公网出口阻断；空缓存断网、完整权限矩阵及 90 分钟证书轮换资格来自相同载荷的[原包验收](../arm64-release-qualification-20261130/README.md)，不把复用证据说成本次新测。

九类标准配方与只读策略均经过管理员双因子、签名发布和激活。当前模型待配置，没有恢复历史模型 Key。`native-business-read-acceptance.json` 为七类认证业务读取；`native-source-qualification.json` 为原有限探针的四类真实指标、原始日志和负向隔离；`native-source-worker.json` 为新 Worker 的当前采样。来源/权限导致的 partial、未知及历史缺口继续保留，不提升为完整观测。

有限探针必须先有真实持久归档才能删除，见 `history-read-fixture.json`、`steady-inventory.json`。`protected-evidence-before.json` 对三个真实归档事实先经原生认证 API 解密回读，再独立核对精确对象版本、密文摘要和 COMPLIANCE 保留期。新环境自己的保护策略继续启用。

`browser-acceptance.json` 与 `arm64-browser.png` 是直接访问 `https://192.168.139.2:30443` 的真实 Chrome 登录；独立验证新 CA 和 IP 主机名后，在专用临时浏览器配置中精确固定站点公钥。没有改动系统信任或用户浏览器配置，也没有新增常驻转发服务。账号 `ops-admin`；当前口令、MFA、站点 CA 与静态密钥备份位于仓库外 `/Users/mssc/.local/share/ops-platform/current-release-20261130/`，不公开其内容。

## 保留的中断与失败

- 旧环境尚在时，干净 Profile 检测拒绝已有 PostgreSQL，清理后重新检测通过。
- 最初准备缺少私有 kubeconfig；原许可证单独验证有效，没有把准备错误判为许可无效。
- 首次 bootstrap 驱动在正式命令后误读不存在的包路径，未记录该次退出码；保存原输出后，只重置该次没有 Pod/PVC 的新建空命名空间，再重新执行并记录正式退出码 0。见 `attempt-01-bootstrap-driver/`。
- 注册辅助脚本首次使用的系统 Python 缺少 yaml，调用构造前失败；改用仓库已有虚拟环境，没有安装新依赖。
- 中断约九小时后，四小时有限探针已按期限退出。当前时间窗刷新拒绝；保持原 UID 和检查点，使用 24 小时保留内的原有真实观测窗口完成正式来源准入，没有伪造新时间或样本。新 Worker 当前采样另行验证。
- 安装 Cookie 过期导致首次恢复业务阶段失败，原失败输出保存在 `attempt-02-expired-registration-session/`；经原生登录续会话后，业务阶段通过。
- 从隔离目标复制的操作记录初始误带“主环境未修改”字段，已明确更正操作记录并标注原因，原 CLI 输出未改写。

`fresh-main-acceptance.json` 再次核对六组卷与命名空间/安装身份均为新值、旧租户和旧管理员均不存在，当前仅一个原生管理员、迁移 80，稳定构成为 12 个就绪 Pod、11 个 Service、6 个 PVC。重复正式初始化返回 RESIDUAL 并保持身份；`main-read-boundaries.json` 验证匿名与外集群拒绝、伪造租户头不能切换服务端租户，没有创建额外测试账号。最终只读 helper 已删除。`owned-archive-final.json` 的 274 个新环境归档版本包含初次快照的 109 个版本；`protected-evidence-final.json` 对相同三事实精确版本回读，密文与保留一致。

## 验收边界

`owned-restart-acceptance.json`：OpenBao Pod 重建在 20.181 秒内观测到完整业务，其他服务 UID/重启计数未变；API/Worker/Web 滚动重启在 29.931 秒内观测到完整业务。两轮分别完成 302.409 秒、302.417 秒的就绪 Pod/重启计数稳定观察，均零手工解封调用；原命名空间、卷、许可、密钥身份保持，原生会话仍有效。稳定观察是每十秒核对 Pod/计数，不能冒充连续业务 HTTP 采样。`protected-evidence-after.json` 和 `native-source-after-restarts.json` 分别验证原精确归档事实与新 Worker 当前采集。初次业务启动及随后滚动启动时，API 和两个 Worker 各有一次启动重试；计数保留于各轮基线，不归零、不隐去。`startup-retries-final.json` 保存最终终止状态与 previous 日志摘要，原日志保存在仓库外。最终[独立只读复审通过](independent-review.json)，复审者实际查询主环境、数据库、镜像及保留目标；旧目录挂载映射证据缺口已闭合，没有剩余阻断。最终结论见 `main-switch-result.json`。此次不进行物理宿主机/整个共享 OrbStack 引擎重启，不将原包 90 分钟观测说成主环境新测。AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备保持延期；全量页面和全产品完成度不随主环境切换提升。根目录 00～10 正式方案不修改。
