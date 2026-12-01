# 独立复审记录（c5c588c8..da4ba003）

独立只读评审代理按 安全 → 正确性 → 数据完整性 优先级审查整批源码（迁移 81-85、通知域、凭据绑定、权限回执、SQL 构建器、业务归属、管理端）。结论与处置：

## 已确认并修复（本轮）

1. **[安全|严重] 通知出口允许表可被重定向绕过，且响应体片段回流管理页**——`http.Client` 默认跟随至多 10 跳重定向，仅初始 URL 经 CIDR 校验；允许范围内的端点可 302/307 把投递转向任意内网地址，最终响应体（≤128B）写入回执并在通知页展示。**修复**：`DeliveryClient` 禁止跟随重定向（`http.ErrUseLastResponse`），重定向即最终响应并按非 2xx 记失败；新增 `TestDeliveryClientNeverFollowsRedirects` 回归。剩余边界如实记录：DNS 多 A 记录/短 TTL 在拨号时二次解析的理论绕过面未消除（需拨号期 IP 校验，留待后续）。
2. **[正确性|重要] `writeNotificationServiceError` 无 default 分支**——未归类错误（密封失败、原始 pgx 错误）返回 200 空体；且存在永不触发的死分支。**修复**：补 default 500 INTERNAL，删除死分支与未用哨兵。
3. **[正确性|重要] 回执摘要可含非法 UTF-8/NUL 致插入失败 → 重试循环重复发送**——按字节截断可切多字节字符。**修复**：`sanitizeReceiptText` 逐 rune 清洗控制字节并按 128 字节上限截断；新增 `TestClassifySanitizesReceiptText`。
4. **[正确性|次要] 新启用的路由不为既有故障补发**——队列谓词按"该故障已有任意回执"排除。**修复**：改为按 (incident,route) 逐路由积压，与部分唯一索引语义一致；集成断言：迟到 critical 路由补发一次且原 warning 路由不重发。

## 复审判定无需改动

- `sp05_list.go` SQL 拼接全部为占位索引或编译期常量，用户输入均经位置参数——**无注入**。
- 迁移 81-84 全部 9 张表 ENABLE+FORCE RLS 且策略完备；SECURITY DEFINER 函数锁定 search_path、限流——**无 RLS 缺口**。
- 密钥只以摘要出现于响应/审计/日志；令牌先哈希再比较——**无泄露路径**。
- `UpdateChannel` 修订单次递增、业务服务 `Save` 的 FOR UPDATE+版本校验+不可变快照——**无双重递增**。
- 业务服务写仅需 operator（无 step-up）为 L08 既定设计（租户内事务重证 + 双角色分离），记录为接受的设计而非缺陷。
- 未知严重度故障无匹配路由不派发、派发为 POST-then-record 的至少一次语义、回执行可变（重试历史由审计行保留）——记录为已知边界。

## 复审期间的回归发现（自发现并修复）

首轮统一回归 60 个集成测试失败：`NewNotificationAdminRouter` 在 `sp04.Notifications == nil` 时返回错误，导致所有未接通知服务的 Foundation 构造失败。**修复**：nil 服务时路由保持挂载但 fail-closed（503），既有构造方不受影响；抽查 BusinessService/ModelConnection/NativeCommandHTTP/SourceRegistrations 全部恢复通过。
