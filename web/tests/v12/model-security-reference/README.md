# 模型安全扩展独立像素参考

设计来源：冻结 V1.2 原型 `ui-handoff/ops-platform-v1.2-20261020/shared/platform.css`、现有公共设计适配及 `docs/plans/ui-v12-replication-20261021/model-security-visual-baseline-v1.json` 的 SEC-V01～06。原始原型与失败证据保持不变。

`reference.tsx` 是独立静态九态页面，仅使用 React、Ant Design 基础控件与图标。它不导入 `web/src/`、模型页面、权限钩子或 API 客户端，不读取产品 DOM、样式、图片或接口来构造期望值。`design.css` 将已经采用的公共设计适配与安全扩展样式冻结为独立副本，测试构建不再从产品 CSS 生成它。共享库及既有公共设计的正确性仍由其原有验收负责，本参考重点防止实现偏离冻结规范，不能据此追溯证明整个原型复刻无误。

固定条件：1440×960、DPR 1、同一本机 Chrome、zh-CN、Asia/Shanghai、light；Model Fixture 管理员、SP05 配置集群、无运行集群、许可证读取不可用；两条已连接但未准入的现有模型。测试启动器仅提供新建回环服务与已有回环服务地址（随机测试端口），不向参考传入产品渲染结果。SL-091/092 包含真实新增连接后的背景列表。

捕获前等待字体与有限动画结束，鼠标移至画布左上角；可关闭弹窗聚焦关闭按钮，忙碌态使用键盘焦点并聚焦弹窗容器。内容区统一从顶部开始；存在溢出时额外比较底部视图，覆盖双因子输入及底部说明。无限加载动画由截图 API 固定到起始帧。上述是两侧一致的捕获条件，不是图像后处理或遮罩。

截图使用固定 sRGB 配置、关闭部分重绘；两侧以相同的 `will-change: transform` 绘制提示固定主内容、弹窗、内容容器及遮罩的合成层。该提示不替换 transform、不改变布局、颜色、透明度、阴影或模糊，保留焦点环；不使用截图重采样、滤波或像素后处理。

逐图比较全部 1440×960 RGB 像素，容差 0、遮罩 0；任何不同像素均失败。九态均须主视图和补充视图通过。另验证重复截图字节一致，并仅修改产品卡片边框颜色：必须出现像素差异，独立参考必须保持不变。源文件摘要在执行前后核对，禁止运行中更新期望。

构建与执行（仓库根目录为 platform）：

```sh
pnpm --dir web build
pnpm --dir web exec vite build --config tests/v12/model-security-reference/vite.config.mjs
python3 docs/evidence/model-management-closeout-20261126/run-integration.py --browser-only --visual-baseline --pixel-acceptance
python3 web/tests/v12/compare-model-security-pixels.py docs/evidence/model-security-pixels-20261127/browser
```

参考构建只输出临时目录 `/tmp/ops-model-security-reference-dist`；不进入产品 dist、发布包或常驻服务。Go 的静态路由仅在显式测试环境变量启用时存在。

基准变更必须说明设计依据和修订原因，保留此前源文件、截图及失败结果。不能因为产品像素不同而自动更新此目录，不能以产品截图生成金图。`pixel-baseline.json` 的摘要锁定参考实现；摘要更新本身不意味着验收通过。

SL-092 为已完成双因子、请求因上下文超限被拒绝且正文尚未修改的状态，原正文绑定证明仍有效；仅显示验证区域不表示原证明已失效。修改字段会要求重新验证。参考草稿将该按钮错误设为未验证禁用，已按此状态语义修订至 1.0.1，原失败保留。
