# 模型服务管理闭环（P5-03 / L05）实现证据

2026-11-26 续验：部署配置、任务凭据与上下文冻结、迁移至79及浏览器交互已补，严格像素仍未通过、真实模型待验。最新结论见[收口记录](../../../../evidence/model-management-closeout-20261126/README.md)。下文保留本目录初始交付范围。

日期：2026-11-26。源码基线：`26c173315b0ee0eef67eeb2e281184d636a3d0ec`（工作区含本批未提交变更）。
工具链：go1.27.1 darwin/arm64、node v24.21.0、pnpm 12.7.0。

本目录登记 P5-03「四字段模型连接与运行路由」本批交付的机制证据。**不含**浏览器像素级视觉比对（visual 维度）与真实外部模型调用（live 维度）；两者均如实保持未验证。

## 交付范围

1. 合同真源：`api/schemas/ui-v12-model-v1.schema.json`（connectionView 增加 `enabled`、`lastTest`、`admission.taskKinds`；failureCode 增加 `context_exceeded`）、`api/schemas/ui-v12-stepup-v1.schema.json` 与 `api/openapi/platform-v1.yaml`（新增 `model_administration` step-up 操作与 5 个 `/api/v1/admin/model-connection*` 路径）；`make generate` 重新生成 Go/TS 绑定，`scripts/check-generated.py` 通过。
2. 迁移 `00077_model_connections.sql`：`platform.model_connections`、`platform.model_connection_tests`（RLS + api/worker 授权 + 回执不可变触发器）+ `identity.step_up_challenges` 操作约束扩展 `model_administration`；`docs/release/delivery-baseline.json` latest/count 76→77。
3. 后端：`internal/modelconnection`（地址/模型 ID/上下文校验、按部署冻结材料的准入投影、OpenBao Transit 对象绑定封存、有界真实探测）；`internal/httpapi/model_connection_handlers.go`（C-050~C-054，native 会话 + CSRF + step-up 正文绑定 + 幂等台账 + expectedRevision 乐观并发 + 审计）；`internal/app/sp06_runtime.go` 新助手轮次准入要求「已启用 + 已准入 + 连接通过」的连接，旧任务保留冻结 Profile 版本。
4. 前端：`web/src/pages/admin/ModelsPage.tsx`（SL-021 卡片页 + SL-090/091/092/173/174/175/176/324 对话框）、路由/导航开放 `/access/models`。

## 状态语义（不得互相替代）

- 已保存 ≠ 连接可达：创建/编辑执行真实探测（GET /models + 最小 chat completions，先带工具后降级，8 秒上界、禁重定向、256KiB 体限），失败不落库并按检查项返回明细。
- 连接可达 ≠ 已准入：准入仅来自部署冻结材料（baseURL+modelID 一致且上下文不超限才 admitted，引用与证据摘要取自冻结 Profile）；无冻结材料时全部 unknown 且无 profileReference。
- 已准入 ≠ 业务调用成功：live 维度未验（无已授权可用模型服务；当前部署 assistant 处于待配置）。
- 启用/停用只影响新会话；旧 Job 的 `ModelProfileVersion` 不受任何配置变更影响。

## 已运行检查

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| Go 单元（modelconnection） | `go test ./internal/modelconnection/ -count=1` | 通过（含探测真实回环服务器 8 例：通过/鉴权失败/不可达/模型缺失/上下文超限/无工具降级/超时有界/校验与准入投影） |
| Go 单元（identity/httpapi/app/contract） | `go test ./internal/identity/ ./internal/httpapi/ ./internal/app/ ./test/contract/ -count=1` | 通过 |
| 迁移前滚与角色 | `SP03_TEST_DATABASE_URL=<一次性隔离PG> go test ./test/integration/ -run 'TestMigrationScriptsAreForwardOnlyAndContiguous|TestMigrationCLIHasNoDownPath|TestMigrationsAndRoles'` | 通过（隔离容器 127.0.0.1:55432，测试后销毁；不触当前运行平台） |
| 生命周期集成 | `SP03_TEST_DATABASE_URL=<同上> go test ./test/integration/ -run TestModelConnectionAdminLifecycle` | **通过**（10/10 子测试，232 秒；完整输出留存本机 /tmp/ml_final4.log） |
| Web | `pnpm --dir web exec tsc --noEmit`；`pnpm --dir web exec vitest run tests/models_page.test.tsx` | 通过；11/11 |
| 生成一致性 | `python3 scripts/check-generated.py ...` | 通过 |

## 生命周期集成结论

`test/integration/model_connection_http_test.go::TestModelConnectionAdminLifecycle`（真实 foundation 路由 + native 会话双因子 step-up + 幂等台账 + 真实回环模型探测 + 隔离 PostgreSQL）覆盖：

operator 403；创建（真实探测通过才落库、启用、采纳服务上限 32768、准入 unknown 且无引用、凭据仅 `secret://model/<id>` 引用、响应全文无 API Key）；幂等重放返回原回执；列表；停用（revision+1）；过期 revision 409；重测落不可变回执且 operator 读取回执 403；换正文借用证明 403；探测失败（127.0.0.1:1）409 且不落库；审计行存在且不含 Key、库内无明文 Key。

- 最终轮 10/10 通过：operator 403、创建、幂等重放、列表、停用（revision+1）、过期 revision 409、重测不可变回执、换正文借用证明 403、探测失败不落库、审计与密文无 Key。本环境一次性容器时钟间歇滞后曾使共享 MFA 夹具的挑战创建偶发 401（SQLSTATE 22023 的 15 分钟绝对窗口边界；产品集群内 API/DB 时钟同步不触发）；夹具已按“失败语句未持久化即安全重试”语义吸收，历史失败轮记录保留不改写。

## 明确未运行/未通过项

- visual：未做 1440×960 同画布定格图比对（无浏览器运行时授权）；切片 visual=not_verified。
- live：无已授权、可用的模型服务；真实模型调用与回答质量待验；live=not_verified。
- `OPENBAO_MODEL_TRANSIT_KEY` 未配置时封存回退复用 `OPENBAO_MFA_TRANSIT_KEY`（Transit AAD 按对象绑定，不混用材料）；两者皆缺时写操作显式 503。发布包 Chart 值接入留待下个发布周期。
- 未新增/修改：模型市场、计费、套餐；KubeVirt/CDI、Trace、PyRCA、生产 HA；未部署、未替换运行服务、未重建发布包、未推送 Git。

## 关联

- 合同：`contracts.csv` C-050~C-054（已有-新增）。
- 切片：`acceptance.csv` SL-021/090/091/092/173/174/175/176/324（interaction/api/persistence/authorization=passed；visual/live=not_verified）。
- 页面测试：`web/tests/models_page.test.tsx`（11 例）。
