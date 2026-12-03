# 集群与来源：独立安全扩展视觉参考

原始设计取自冻结的 V1.2 SL019/020/104/168–172/364–366，hash 在 baseline.json。桌面画布为 1440×960、DPR1、zh-CN、Asia/Shanghai、同一 Chrome。原始演示全帧诊断与本独立安全扩展逐像素结果分开记录；不能拿安全扩展结果改写原型诊断。

reference.tsx 是独立静态 React/AntD 页面，不导入 web/src、业务钩子、API 客户端或当前产品CSS，不从产品DOM/截图构造期望。公共原生壳由 ../page-visual-reference 独立模块提供。data.json 是明确的视觉协议样本，非实际登录、真实来源/授权或API验收。样本包含已采集Kube、未准入VM、凭据缺失VL、权限失败DF、停用Redfish；登记启用不能显示成全量来源可用。

设计先由 a75b03ff 独立提交，之后才运行有效产品截图；根级开发中断时的基准草稿见 history/v1.0.0，原始字节保留。基准修订均需独立原设计/旧公共原语依据，而非按像素失败扩大容差：

- 1.0.1：共享 StatusPill 应为 v12-status；Kube样本使用合同已有 readonly_scope_verified 和 sourceRevision3。根智能体独立确认，在首张有效来源截图前纠正。
- 1.0.2：SL020原型动作字面为“添加数据来源”，旧driver/草稿误沿用改造前“新建数据来源”，在来源页尚未捕获前纠正。
- 1.0.3：原生安全说明 .muted 引用任务前 2d8f8bd3 styles.css 的 #617183，根智能体独立核验；仅局部参考补齐，原型正文颜色和公共冻结CSS未改。
- 1.0.4：根智能体独立检查旧 Details.tsx/presentation.ts，确认适用范围与两项技术信息的既有共享结构；纠正错误简化英文 dl 草稿，静态实现 AntD Descriptions，保留可展开的完整scope/标识。没有导入生产组件。
- 1.0.5：独立核对 2d8f8bd3 styles.css199–202/408–413，补齐同一共享 Details 的 fixed table layout、155px标签和安全换行。失败帧始终保留。
- 1.0.6：根智能体独立核对 styles.css427–431，补齐共享技术摘要的 8px 纵向 padding 与 cursor；其余适用 Details 公共规则已整体核对。
- 1.0.7：根智能体独立核对任务前 PermissionStatus46–54、CredentialStatus62–72、CollectionStatus31–34、Details 计数文本：静态 JSX 保留原有标签/数值分段，文字、样式、几何均未修改。

必要安全扩展包括真实角色壳、许可状态、正文绑定双因子、不回显凭据、登记与材料两阶段，以及登记/权限/材料/采集/查询分别呈现。弹窗660px/88vh、抽屉540px/100vh、卡片头60px及间距取原型规范。SL169/170映射到实际登记阶段，SL172映射真实连接材料编辑，SL171是已有证明检查，不伪装成网络重测。所有安全表单保留，溢出时两侧都比较底部帧；无安全区域遮罩。

捕获条件对两侧一致：1440×960/DPR1、字体就绪、有上界的有限动画等待、前景页面、鼠标左上角、取消偶然控件焦点。Tab、可见键盘焦点和 Escape 另行实际验证（不以无焦点截图替代）。Chrome 使用 sRGB、关闭部分栅格和线程滚动、单栅格线程、绘制前完成所有合成阶段；两侧同用已验收模型/归属协议的 `.v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask{will-change:transform}`。不改页面布局、透明度、颜色、阴影或 blur。每张图连续两次截图字节须相同，至多6次，每次100ms，未就绪帧全部保留；只看同侧字节稳定性，不读取跨侧像素差选图。原始图无后处理；比较所有RGB像素，容差0、遮罩0。独侧产品标题色变异须失败，参考图保持0差异；原型、参考、公共独立壳源码前后 hash 一致且初始锁校验通过。

早期协议曾强制关闭按钮焦点；后续改为两侧一致取消偶然焦点，并补独立键盘行为检查。软件渲染试验 attempt20 仍有真实差异，明确失败；不是最终协议。attempt11–15 的巨大 Buffer 深度断言诊断导致内存终止，后改 Buffer.equals，保留失败而不把中断算通过。负例原用圆角边框，因其自身抗锯齿不稳定而改为产品标题色；不涉及基准或正常页面内容。

构建/执行（仓库根）：

    cd web
    node_modules/.bin/vite build
    node_modules/.bin/vite build --config tests/v12/access-security-reference/vite.config.mjs
    cd ..
    node web/tests/v12/access-page-pixels.mjs docs/evidence/ui-access-pixels-20261202/final
    python3 web/tests/v12/compare-page-pixels.py docs/evidence/ui-access-pixels-20261202/final --expected SL-019 SL-020 SL-104 SL-168 SL-169 SL-170 SL-171 SL-172 SL-364 SL-365 SL-366

输出是本地临时静态服务与显式协议夹具，不是部署，不进入产品dist或发布包；服务/浏览器在finally退出。本机仅有ARM64，不宣称AMD64或外部来源运行验收。
