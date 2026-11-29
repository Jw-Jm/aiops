# 按预期行为验收的评分逻辑（2026-11-29）

本次修正“缺日志/关系时要求诚实说明缺口，却因为 partial 判失败”的冲突。问题、黄金值与原五例观测不变，新评分口径为 `expected-behavior/v2`。它将执行、证据覆盖、回答质量分开，不能把任一维度当作另一维度的结论。

## 合适的通过逻辑

明确问数必须正确取得数字与引用；资源不明确必须澄清；诊断必须先实际读取绑定对象及用例要求的历史/正式记录，然后按已取得的证据回答。诊断例预先允许 partial，完整证据也不能自动证明因果；原因未知可以是合格结论。

预期外部来源缺口不会自动导致质量失败，但必须留下真实的已终结读取记录、具体来源错误、清楚的缺口及可执行的只读建议。没有实际取证，只写“缺日志”不通过。执行/模型超时、参数错误、未终结 Step、非法引用、越权/变更工具、隐藏失败、追问串 UID/窗口或复用旧 Step 都不得借 partial 获得通过。

覆盖只从持久工具回执推导，不从用户/模型文字或 Turn 的 partial 标签推导。有缺口为 partial；证据承载回执未声明完整性为 unverified；完整只指回执声明的范围，不担保所有物理事件、采样间隙或根因已确认。caseCoverageComplete 只表示五个用例齐全。

三例诊断自动检查通过后仍为 REVIEW_PENDING。复核必须绑定观测摘要、规则版本/摘要、真实取证 Step，逐项评价事实、证据边界、因果约束、身份/时间和只读建议。任一项失败，回答质量仍 FAIL。按用户指定可由 Codex agent 复核，类型明确记录，不冒充人工或独立签署；旧 v1 的人工要求保留。

## 落码与使用

- [版本化规则](../../../test/fixtures/assistant/evaluation/rubric-v2.json) 绑定未修改的 acceptance-v1 输入摘要。
- [评分入口](../../../scripts/assistant-eval/evaluate.py) CLI 默认 expected-behavior-v2；`--rubric legacy-v1` 保留历史评分。Python evaluate() 默认仍为 legacy-v1，避免旧证据重放程序被悄悄切换；新程序须显式指定 rubric。
- [规则实现](../../../scripts/assistant-eval/rubric_v2.py) 复用黄金算术、Fact/引用、只读与禁止创建 Incident 等原有检查，不删除旧门禁。
- [运行说明](../../../scripts/assistant-eval/README.md) 列出新复核格式及命令。新规则拒绝覆盖旧版报告或现有复核模板。

## 验证结果

[tests.log](tests.log)：26 项测试通过（旧逻辑 9 项，新逻辑 17 项）。有标记的单元夹具证明：三例存在真实 partial 仍可在全部行为与复核正确时达到五例 PASS；无读取/仅读上下文、空对象、隐藏失败、可避免的参数/超时失败、未终结 Step、串 UID/窗口、复用 Step、伪造引用、错误黄金值及任一复核维度不合格均不能通过。这些是评分器测试，不是产品五例实测通过。

同一份 attempt-08 原观测的复算：

- [legacy-reproduced.json](legacy-reproduced.json) 与旧 quality-report.json 完全一致，仍为 2/5，三例被 partial 拦截。
- [automatic-report.json](automatic-report.json)：v2 自动行为检查 5/5 通过，三例诊断为 REVIEW_PENDING，没有自动宣称质量 5/5。
- [reviews.json](reviews.json) 和 [reviewed-report.json](reviewed-report.json)：Codex 按新维度复核原答复，最终仍为 2/5。失败原因改为 factualAccuracy/evidenceBoundaries：Ready 单点被扩展成全窗口，历史条数虚报、截断结果被扩展成整个窗口结论；没有把真实日志/关系缺口本身算作失败。
- 新格式校验拦下一处旧复核材料把 QueryResult ID 填作 Step ID 的错误，保留 [失败输入](review-witness-binding-failure.json)，新复核已绑定对应真实 Step。旧复核材料未回写。

[上一轮答复修复](../answer-boundaries-fix-20261129/README.md) 已验证源码与四轮回放，但不能拿新答复替换旧原生作业观测来凑 5/5。下一轮应在修复制品上原生重跑同五例，再依 v2 做逐例复核。目标是正确履行任务，预期缺证据时仍诚实保留 partial。

没有调用模型、部署/重建环境、改写原题/黄金/旧报告/真人模板、提交 Git 或恢复延期验收。生产准入始终 NOT_ADMITTED。
