# L12 受控作业模板闭环证据（2026-12-03）

分支 `l12-job-templates`（独立工作树），基线 `de931854`，实现提交 `74e7a580`。
迁移编号 00087 与 OpenAPI 路径族待主协调智能体归属确认后统一整合。

## 范围

P6-02 四条冻结合同首次落地（此前代码零实现，`contract-owners.json` 记
`exact_public_operation_missing`）：

- `GET /api/v1/job-templates`（C-089）
- `POST /api/v1/job-templates`（C-090）
- `POST /api/v1/job-templates/{templateId}/previews`（C-100）
- `PATCH /api/v1/job-templates/{templateId}`（C-125）

## 关键设计事实

- 命令文本不入库：受控操作是服务端枚举的固定命令族（logs/describe），拼接格式
  仅存在于 `internal/jobtemplate/domain.go` 的 `Compose`，模板与请求不携带任何
  shell 文本 —— "不自由拼接 Shell" 由结构保证。
- 预览不产生任何执行/确认/评估状态；仅审计 `job.template_previewed`
  （含命令 sha256 摘要与目标 canonicalId）。预览响应显式携带
  `executesNothing: true`。与执行的关联经"不可变版本 + 预览审计摘要"追溯。
- 版本 append-only：`platform.job_template_versions` 有 BEFORE UPDATE/DELETE
  触发器拒绝改写；修订永远新增 version = latest+1，`expectedRevision`
  不一致返回 409 CONFLICT。
- 参数为字面量：服务端按 kind 定义类型/必填/边界/字符集（DNS-1123 子域与标签、
  lines 10–500），拒绝一切非字面量输入；web 端仅做同规则预检，服务端是唯一权威。
- 权限全部服务端复核：tenant 事务 + native 会话证明复核（identity.mfa_session_proof）、
  `graph.EffectiveTx` 活动范围（列表按调用者 namespace 过滤，预览按目标
  canonicalId `Allows`），未知/停用集群与无授权目标一律 403。
- 写操作走共享幂等账本（`create-job-template`/`revise-job-template`）；
  同键不同请求摘要=409，同键同摘要=重放原响应。每次调用重新复核会话与授权。
- 模板操作不执行命令，因此不新增 step-up 面；真正的执行仍走既有
  risk-assess → risk-acknowledge → command-executions 全链（含 step-up 与
  execution_unknown 对账），本切片未改动该合同。

## 测试与结果（均在本工作树实际运行）

单元（无 DB）：
- `go test ./internal/jobtemplate/`：参数校验表（15 类非法输入含 shell 元字符）、
  固定拼接、名称/命名空间校验、JSON 参数解码 — ok
- `go test ./internal/httpapi/ -run TestJobTemplate`：写操作强制 Idempotency-Key、
  403/400/404 映射、游标锚点防越权 — ok
- `go vet ./internal/jobtemplate/ ./internal/httpapi/` — ok

合同：
- `go test ./test/contract/`（全包，含 TestOpenAPIConventions 幂等声明/
  ErrorEnvelope/operationId 门禁）— ok
- `test/integration TestMigrationScriptsAreForwardOnlyAndContiguous` +
  `docs/release/delivery-baseline.json` migrations latest/count → 87 — ok

集成（真实 PostgreSQL，一次性迁移库，真实 RLS/触发器/审计表）：
`SP03_TEST_DATABASE_URL=... go test ./test/integration/ -run 'TestJobTemplate|TestMigrationScripts'`
— ok。覆盖：创建+幂等重放+同键异摘要冲突+重名冲突；过期 expectedRevision 409；
修订成功（v2 published）；v1 历史内容不变且 UPDATE/DELETE 被触发器拒绝；列表按
调用者 namespace 服务端过滤（窄授权者看不到越权模板）；draft 预览拒绝；published
预览命中库存 Pod（canonicalId/命令文本/medium 风险/executesNothing）；命名空间
不匹配、目标不存在、参数越界、窄授权者预览均按预期拒绝；跨租户隔离；审计事件
（2 saved + 1 previewed）；无 app.tenant_id 时 RLS 过滤全部行。

Web：
- `pnpm exec tsc --noEmit` — ok
- `pnpm test`（vitest 80 文件 439 用例）— ok（含新增 tests/job_templates.test.tsx
  与 tests/job_template_drawer.test.tsx：409/403 文案映射；draft 模板"使用模板"
  禁用并提示"只能使用已发布模板。"；预览结果展示面（警示文案/命令文本/目标/
  范围/风险）；修订 409 冲突文案与 expectedRevision 载荷）
- `node --test ./test/*.test.mjs` 合同脚本 — ok
- 预览结果展示抽为独立展示组件 `PreviewResult` 以便组件级验证。antd Select 的
  选项提交（onChange）在 jsdom 下不可驱动（鼠标/键盘/userEvent 均不生效，
  2026-12-03 实测），"选择 Pod→生成预览"的完整交互流只能在真实浏览器覆盖。

生成物：
- `make generate` + `make check-generated`（oapi-codegen、sqlc、orval 零漂移）— ok

## 验收边界声明

- 单元/集成/合同：见上，均为真实运行。
- 浏览器验收：未运行。e2e（`tests/e2e/`，Playwright）绑定 192.168.0.63:18643
  独立开发环境 + 外部 QA 输入（OPS_WEB_QA_INPUT）+ CA 可信沙箱 Chromium CDP
  （OPS_WEB_QA_CDP），该环境运行已发布构建且 2026-12-03 从开发机不可达；按
  "不部署、不制包、不修改主环境"边界，未将本分支部署到任何共享环境。UI 组件
  级验证以 vitest+testing-library 真实 antd 渲染替代（见上），完整交互流
  （选择 Pod→生成预览→警示展示）待环境可达后由 Playwright fixture spec 覆盖
  （仓库已有 fixture 类 e2e 先例：boundary_fixtures.spec.ts）。
- 真实执行验收：不属于本切片新增面 —— 模板产物只是预览草稿，执行仍走既有受控
  执行链路（其真实执行验收沿用既有证据，本切片未改变该机制）。

## 复跑说明

1. 一次性 PostgreSQL（本机 Docker，镜像 75731e2765e7，容器
   `ops-resource-service-pg-20261201`，端口 127.0.0.1:32768；密码用
   `docker exec <容器> printenv POSTGRES_PASSWORD` 获取）：
   `SP03_TEST_DATABASE_URL=postgres://postgres:<pw>@127.0.0.1:32768/postgres \
    go test ./test/integration/ -run 'TestJobTemplate|TestMigrationScripts' -count=1`
   注：写审计的集成库按 harness 规则会留档不自动清理（reason=audit.records）。
2. 单元/合同：`go test ./internal/jobtemplate/ ./internal/httpapi/ ./test/contract/ -count=1`
3. Web：`pnpm --dir web exec tsc --noEmit && pnpm --dir web test`
4. 生成物漂移：`make generate && make check-generated`

## 已知限制与未完成项

- 迁移编号 00087、OpenAPI 新路径族、生成物归属：待主协调智能体统一整合；
  `prepare-migration-source.py --check` 因新迁移出现准入摘要漂移属设计内，
  留待下个发布包构建时更新，不在本切片伪造。
- 历史 CommandExecution 不直接携带模板版本（改公共执行合同需先协调）；
  绑定追溯 = 不可变版本行 + 预览审计摘要（subject+digest）。
- web 浏览器级验收未运行；作业模板抽屉的实际渲染需在浏览器环境复核。
- 集成测试以 legacy role_bindings 模拟授权主体；native 会话链路复用了与
  action 相同的 `identity.mfa_session_proof` 复核代码路径，未另建 fixture。
