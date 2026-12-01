# 资源接入与业务服务归属批次进度

本批目标见 `docs/plans/resource-service-closure-batch-20261201.json`。当前完成业务归属后端源码与隔离机制回归，整批仍在开发。主环境继续运行原已验收的 3c5 包，未部署本批代码、未重建安装包。

业务服务独立于 Kubernetes Service，按稳定 Canonical ID/UID 维护关联，包含名称、环境、责任团队和受限负责人。迁移 81 新增四张租户隔离表；修订快照不可修改，业务行、关联、修订、审计和幂等回执在同一事务提交。仅有平台管理员角色不能获得业务操作权，写入及重放在事务内重证当前原生会话和 operator 范围。成员选择只返回覆盖全部归属范围的有效负责人，不开放账户总目录。部分资源越权的服务整体隐藏。

四个原公共操作 C-083/C-084/C-101/C-126 已声明并接入正式 Foundation；另增加受限成员选择操作。公开 JSON Schema 与 Go/TypeScript 绑定同源生成。解除最后一个关联仍保留服务原来的 namespace 权限边界。停用或收窄来源、已删除资源、已失去资格的负责人分别如实显示 unavailable/retired，不按显示名替换身份。

`business-service-native-http.json` 绑定最终源码及 `business-service-final-race.log`，12 组原生账号 HTTP 处理链（进程内 httptest 请求）/真实隔离 SQL 检查及竞态检查通过：成员范围与双角色隔离、持久创建与精确重放、非法及越权输入/CSRF、修订冲突和不可变历史、并发单一成功、部分服务隐藏、租户 RLS/空成员选择器、同名新 UID 不继承、停用负责人、停用来源、解除最后一个关联保留范围，以及认证后/写事务前撤权阻止提交。未把这些机制测试说成真实来源或产品验收。

失败记录保留：attempt-01 为新测试文件未使用导入导致编译失败；attempt-02 的查询测试没有转义 Canonical ID 内的 `+`，服务器按无效参数拒绝，修正客户端 URL 编码后通过；attempt-03 为原 7 组检查通过，attempt-04 扩展到 11 组，attempt-05 为 12 组及空服务边界；attempt-06 为合同编码声明修正后的重验，最终 `business-service-final-race.log` 又覆盖来源范围收窄，不以旧日志代替新源码。初次测试数据库的 internal 网络未发布 loopback 端口，确认平台表为零后仅删除本批拥有的空容器/空网络/空卷重建，见 `postgres-attempt-01.json`。现测试实例使用独立网络和 loopback 端口，不声称公网出口阻断。测试凭据位于仓库外受限目录，含审计的测试库保留，不绕过保护清理。

代码生成原先用 `go generate ./...` 扫描到本地离线构建模块缓存而中断；`make generate` 改为仓库中实际拥有生成指令的 `api` 与 `internal/persistence` 包，不搬移或删除旧缓存。`check-generated` 继续在 Git 排除规则下隔离重建并比较全部既有生成物。

尚待：SL-124/341/342/343/434 抽屉、编辑、相关故障、登记和校验状态的真实页面、逐态视觉；资源详情及告警/故障归属读取贯通；L04 接入维护全链路缺口；适用通知闭环；统一回归、独立复审、唯一候选包与 ARM64 安装/重启及最后主环境切换。AMD64、KubeVirt/CDI、Trace、PyRCA、生产 HA/灾备保持延期。没有把 12 组检查外推为 L08 整项完成。

源码检查：`go-unit-contract-final.log` 中业务包、HTTP 包和合同包通过；`check-generated-final.log` 中隔离重生成比对通过；`web-tsc-final.log` 的 TypeScript 检查退出码 0；`migration-roles.log` 的连续性、权限和从迁移 1 升级到 81 检查通过。首次合同门禁因缺少 Canonical ID 查询格式及 allowReserved 声明失败，保留 `go-unit-contract-attempt-01.log`，修复后再验通过。进度校验最初因四操作仍标“拟新增”失败，按实际公共声明更新当前 contracts.csv 后通过，原始计划及旧失败不改写。
