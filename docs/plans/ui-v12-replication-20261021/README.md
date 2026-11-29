# V1.2 复刻与接入实施文档

2026-11-27 更新：[独立安全扩展九态像素验收](../../evidence/model-security-pixels-20261127/README.md)已通过：主视图9/9、底部3/3、零遮罩/零容差/零差异，两轮隔离复验。下文旧批次结果保留为历史；原始未扩展原型比较未改写。

2026-11-26：P5-03 [模型安全扩展视觉基准 v1](model-security-visual-baseline-v1.md)已明确；[九态设计符合性证据](../../evidence/model-security-visual-baseline-20261126/README.md)为 9/9（415 项）。原始全屏像素比较失败保留，不能据此晋升全屏 1:1。

2026-11-26：[项目需求与进度总账](../../release/project-ledger.md)汇总本计划与全项目需求。当前 `contracts.csv` 实际为 **179 项**（123 项已有、56 项拟新增），下文 177 项为旧说明；任务状态取进度表，不使用初始 `tasks.csv` 的“待实施”覆盖实际进展。全量 458 切片视觉验收仍未完成。

当前实施状态请读 [task-progress.csv](task-progress.csv)、[acceptance.csv](acceptance.csv) 和 [最新接续](continuation-handoff.md)。`tasks.csv` 与 `original-plan/` 的“待实施”是初始方案基线，由 validate-plan.py 保护，不表示当前代码尚未开始；运行证据和任务状态按实施总账更新。2026-11-09 补正见 [覆盖映射](../../evidence/scope-history-combinations-20261109/ledger-coverage.json)。

日期：2026-10-21。当前交付为方案、清单和方案自审，不启动业务实现或环境变更。

建议阅读顺序：

1. [详细实施方案](implementation-plan.md)：范围、现状、技术方案、9 个阶段、进入/通过条件、模块改造、迁移和回退。
2. [方案复审](review.md)：已发现并修正的合同、身份、视觉基准和范围问题，以及实施时必须验证的条件。
3. [39 项任务清单](tasks.csv)：主任务、依赖、责任角色、具体工作、目标代码、交付和验收。CSV 使用 UTF-8 BOM，可用电子表格直接打开。
4. [458 个切片交付映射](slice-map.csv)：逐片主任务、关联任务、接口族和候选合同、代码、六项验收及证据栏。
5. [接口操作清单](contracts.csv)：区分现有与拟新增操作。路径和字段为现状核对或设计建议，不代表拟新增接口已经存在。
6. [基准记录](baseline.json)：正式仓库 HEAD、既有设计源、模块切片数和原型证据。
7. [开发提示词](development-prompt.md)：可直接交给开发 Agent，要求按任务依赖实施、真实接入并逐切片验收；本次提供提示词不启动开发。

设计参考沿用[现有切片包](../../../../ui-handoff/ops-platform-v1.2-20261020/manifest.json)，不复制一套新 HTML，不改写原型及根目录正式文档。

## 当前数量

- 22 个菜单页面，458 个设计基准切片。
- 39 个实施任务包，按依赖推进；P0 核实后估时，不按切片张数估算工期。
- 当前接口清单 177 项：94 项现有合同的复用/适配/改造，83 项拟新增操作；其中 C-009/C-010/C-011 已有 P2-02 源码实现但未做运行验收。方案基准 138 项（62 现有、76 拟新增）保留在 `original-plan/contracts.csv`；P0-02 逐动作核实补录 28 项 OpenAPI 已存在但原清单遗漏的操作，另加 C-139 执行配置版本退役；P0-03 再补 9 项拟新增操作 C-168～C-176；P0-02 另补 validation-only C-177。
- 现有合同状态表示已在 OpenAPI 核对方法与路径，并在 `evidence/contract-audit.csv` 定位处理器与服务；不表示本轮完成运行验收。
- 拟新增操作是 P0 合同设计输入；核实底层能力后可以合并或调整，但必须同步清单和切片，不以调整清单为由遗漏功能。
- 逐动作/字段绑定见 [act-bindings.csv](evidence/act-bindings.csv)、[form-bindings.csv](evidence/form-bindings.csv)、[confirm-bindings.csv](evidence/confirm-bindings.csv)、[form-inventory.csv](evidence/form-inventory.csv)、[nonform-inventory.csv](evidence/nonform-inventory.csv)；458 状态见 [state-bindings.csv](evidence/state-bindings.csv)。动作区分 open/prefetch/submit/confirm/local，表单覆盖 54 种（53 种 snapshot DOM + 隐藏 login；含 8 种不在 recipe 提交步骤中的表单）。这些都是静态源码核实，不是运行验收；P0-02 仍待复审。

## 清单填写规则

- `slice-map.csv` 的原型路径相对整个 `ops` 项目；`code_targets` 和 `existing_code_candidates` 相对 `platform`。
- 切片主任务按最上层状态和主场景分配，来源模块表示进入该状态的上下文。跨模块入口会出现主任务不同于来源模块的情况。
- `contract_ids` 为待核实的候选接口族，不表示每片都调用该族全部接口；P0 按实际进入步骤精确到请求、方法及字段。
- `visual_status`、`interaction_status`、`api_status`、`persistence_status`、`authorization_status`、`live_status` 六项独立维护，不继承原型通过状态。
- 纯展示/导航可以把确实不适用的后端项标为“不适用”，但须填写理由；不能用它代替未实现的业务操作。
- 验收证据记录实际制品、环境、数据类型、切片、请求/任务标识和截图/日志引用；秘密材料不得写入这些 CSV。

## 只校验本方案

从本目录运行：

```sh
python3 validate-plan.py
```

检查数量、映射、任务依赖无环、已有/拟新增 HTTP 方法与路径、候选代码及相对链接。运行结果写入 `validation.json`，不连接数据库、远程环境或执行浏览器业务测试。

主方案和接口表最终通过本目录自审，业务功能、正式前端像素比对和实际运行仍为后续实施任务。生产发布、KubeVirt/CDI 和完整 Trace 不由本方案恢复。
