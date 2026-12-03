# 业务归属五态页面像素验收

范围仅为页面 1:1：实际生产 AppShell + ResourcesPage 打开 SL-124、SL-341、SL-342、SL-343、SL-434。API 使用明确协议夹具，未知请求 501，无后端回退。视觉通过不代表 live 接入或服务端授权验收。未部署、未制包、未修改主环境。

最终记录为 attempt-08/pixel-comparison.json：1440×960、DPR1、全帧、0容差、0遮罩。五态主视口及各自文档底部补帧均要求零差异。每态产品和参考分别重复截图检查字节一致，参考源文件前后 SHA256 相同。仅产品抽屉标题边框变异的负对照必须被检测，独立参考同时保持不变。

## 独立基准与修订

独立参考位于 web/tests/v12/ownership-security-reference，公共独立壳位于 web/tests/v12/page-visual-reference。先提交设计与源摘要，再调产品；不导入产品源代码构造期望。冻结原型、合同必要扩展及其边界见 baseline.json 的 OWN-V01～06。稳定 UID、范围、候选、双角色、修订/幂等及安全确认均保留。

1. 初始1.0.1保留于Git与attempt-01。参考同时挂载Modal/Drawer时叠层错误，且背景草稿采用旧产品整卡内边距，不符合原SL124卡头。复审批准按原型卡头min60/17×20/border与工具栏修正；额外真实筛选保留在“更多筛选”。Modal显式1100落实既有OWN-V06顶层语义，非放宽容差。更新1.0.2，失败保留。
2. attempt-02表格选择器被AntD默认覆盖。批准只提高独立参考选择器优先级落实已冻结header12×18/font500/#7b8499与body15×18；数字不变。更新1.0.3，失败保留。该次capture头版本旧值1.0.1不作为验收，实际来源摘要仍保留。
3. attempt-03前景完全一致，背景搜索框角落有12/5/13/5/5低位blur栅格差异。经复审采用既有模型九态相同合成层提示，两侧一致will-change:transform；未改变transform、颜色、透明度、阴影或backdrop blur。协议见capture-protocol-v1.json，失败保留。
4. attempt-04五态主视口0差异，但尚未覆盖页面实际滚动，不作为最终全量证明。
5. attempt-05新增双方document/main/shell/drawer-body/drawer-content/modal-body滚动测量。文档1349/960溢出，需要补帧；底部分页文字暴露296～329像素差异。负对照还错误地拿滚动前参考验证滚动后栅格，导致无关变化。attempt-06仅SL124诊断，证明同文案产品6个文字节点累计宽171.25px，独立参考单节点171.1875px。仅产品改为同义模板字符串单节点；参考未改。负对照用变异前即时参考快照验证因果隔离。
6. attempt-07五态主视口+底部均通过；attempt-08进一步逐态双侧重复截图，作为最终报告。所有历史失败与诊断保留。

## 滚动与原始原型

逐态pixel-captures.json记录双方各容器scrollHeight/clientHeight/scrollTop/overflowY；任一侧溢出均对双方滚到底补帧。当前document两侧1349/960，底部scrollTop389；Drawer与Modal内容未溢出仍保留测量。未用默认fixture无溢出推断无需检查。

原始原型逐态截图与差异只记入attempt-08/original-prototype-diagnostics.json；因原型演示授权/身份/合同数据不符合当前安全要求，不冒充原始1:1已通过。必要安全扩展后的五态通过与原始差异严格分开。

## 检查与复现

interaction-regression.log保留原19项；interaction-regression-final.log为相关两文件21项全过，包含缺少确认不写入、缺严重度如实未提供。typecheck.log为空且退出0；产品及独立参考构建日志保留。

从web目录执行现有依赖中的vite build、vite build --config tests/v12/ownership-security-reference/vite.config.mjs，再执行node tests/v12/ownership-pixels.mjs ../docs/evidence/ui-ownership-pixels-20261202/新目录。仓库根目录执行python3 web/tests/v12/compare-page-pixels.py 对应目录 --expected SL-124 SL-341 SL-342 SL-343 SL-434。Chrome为本机已装版本；未下载依赖。

脚本finally关闭本批Chrome浏览器及临时HTTP监听，运行完成退出0；没有启动持续Vite服务。未触碰主环境。
