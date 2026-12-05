# 2026-12-04 项目收口批次

范围以 `scope.json` 为准：告警/故障 81 态、模板 6 态、通知 16 态；可用来源真实验收；下一包发布准备。本批没有构建发布包、安装或切换主环境，没有新增运行服务。代码自审见 `code-review.md`，不冒充独立复审。

## 验收口径

页面以冻结的 V1.2 原稿几何和显式安全扩展合同为依据。参考工程独立编写，不导入产品组件，不以产品截图生成预期图。完整 1440×960、DPR 1、零遮罩、零容差，溢出内容增加底部比较；最终协议每个状态独占全新浏览器进程/上下文，并固定 --disable-lcd-text 灰阶文字栅格；截图前双方执行相同的 961→960 视口高度恢复和两次固定底部/顶部预绘制，重建滚动与遮罩背景图块。最终画布仍严格为 1440×960，没有裁切、缩放、遮罩或差异容差。同侧稳定截图、重复截图、仅修改产品标题颜色的负面试验和前后参考哈希共同成立才算通过。原始原稿截图仅用于追溯，不能代替安全扩展参考。

`web/tests/v12/project-closeout-pixels.mjs` 只读取声明的协议数据，未声明请求以 501 拒绝，禁止写请求。双方回放时间固定为 2026-12-02T01:40:00Z；AI 入口双方明确展开来源“事件响应”菜单，保留相同导航状态。运行中历史调查使用本测试独占的本地只读 SSE 服务和三条声明事件，随后仅发心跳；结束即关闭连接。协议页面不证明真实授权、持久化、模型调用或回答质量。

Finding/v2 不存在 incidentId、resolvedAt：关联身份来自故障过滤后的记录，恢复时间标为“恢复观测”。列表使用实际 createdAt 登记时间。故障摘要标题来自受当前范围保护的关联告警；RCA 状态仅在冻结材料仍获授权时显示，否则待验收。相应 SQL/权限测试在 `incident-summary-native-attempt01.log`。

## 已有真实验收

- `source-live-attempt01/source-managed-live-owner.json`：独占 Kubernetes、真实 TLS OpenBao Transit、TokenReview、API 密封、动态 Worker 解封读取；三阶段及重启/撤销通过，清理自有环境，主环境标识不变。
- `source-browser-attempt02/report.json`：浏览器→原生 Foundation→SQL 来源维护闭环通过；浏览器材料保护器/探测为 fixture，真实 Transit 证明见上一项。
- `victoria-live-attempt03/result.json`：真实 VictoriaMetrics 与 VictoriaLogs，TLS+Basic、空库拒绝、同 UID/租户/命名空间受控样本、范围扩张拒绝、错误密码拒绝、停用清除材料，两项真实后端测试及三阶段通过。测试样本不属于用户生产数据。
- `notification-native-browser-attempt02/report.json`：原生 Foundation/SQL 与隔离 TLS 接收端，新增通道、密封地址更新、受控测试、重试、路由五次真实写入通过。该浏览器场景的材料保护器为隔离测试实现，不代替通知模块真实 Transit 和候选包安装验收。
- `forward-migration-arm64.json`：隔离 ARM64、受限迁移账号、全新 1→88 及 79→80→88、强制 RLS、旧覆盖记录和幂等重试。
- `migration-offline-rebuild.json`、`migration-offline-rebuild-amd64.json`：空模块/构建缓存、禁止依赖网络、离线重建与既有合格 CLI 一致；AMD64 为 ARM64 主机交叉构建，未执行 AMD64 二进制。

## 失败记录

所有 attempt 目录及失败日志保留，不用成功记录覆盖。早期参考错误包括不存在的 Finding 字段、嵌套层级、缺少原生间距/表格主题、抽屉双列挤压和空 Space 占位；均版本化修正后重新冻结。早期脚本就绪条件曾错误要求 Drawer 标题为 heading，失败不作为页面验收。长批次共享浏览器还曾出现非固定状态的导航背景栅格差异（底部比较与逐态复测一致），隔离浏览器和固定文字栅格仍未消除差异，随后采用固定视口图块重建和滚动预绘制并重新跑完整 103 态，不挑选成功帧拼接通过。曾尝试浏览器视图传输，但返回尺寸不满足 1440×960，已拒绝该实验；最终仍使用原始完整视口截图通道。

`sp05-integration-integrated01.log` 是不合格的广泛运行：普通 SQL/API 用例通过，但 live/archive/Keycloak 用例缺少指定二进制、发行方和 OpenBao 配置，不能宣称全套 SP05 通过。未降低测试门槛或将缺材料改为跳过通过。

`web-full-integrated-attempt02.log` 的 459 项通过。最终 `web-tests-final02.log` 包括新增审计绑定测试，460 项 Vitest 与 6 项流式读取测试全部通过。`web-tests-final01.log` 在并发负载下三项触及 5 秒门槛，原日志保留；未放宽门槛，已完整重跑。

## 交付边界

下一包准入步骤见 `release-preparation.json`。Redfish 和 DeepFlow 用户确认暂无后端，真实验收继续 not_verified。AMD64 原生安装验收、KubeVirt/CDI、Trace、PyRCA、生产 HA 继续延期。103 态仅为本批范围，全项目 458 态不能据此宣称全部完成。安装、自动解封、重启与离线清理重装需要对后续唯一候选包重新验收。

## 最终结果

本批 103/103 态零差异通过，各完整批次含重复、负面和参考完整性检查，见 `result.json`。工作区统一 71 态结果为 `incidents-pixels-warmed-final01/pixel-comparison.json`；其他为模板 6、告警列表 10、通知 16。总账 visual 50→153/458，仅提升视觉维度，工作流总项保持 in_progress。未构建发布包或部署主环境。
