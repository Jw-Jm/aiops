# 运行总览：独立视觉参考（本批新增）

原始设计取自冻结的 V1.2 SL-006/097/119/120/337/338/339/003/004/118，hash 在 baseline.json。桌面画布 1440×960、DPR1、zh-CN、Asia/Shanghai、同一 Chrome。原始演示全帧诊断与本独立参考逐像素结果分开记录；登录族（SL-001/002/005）不在本参考范围（见批次 README）。

reference.tsx 是独立静态 React/AntD 页面，不导入 web/src、业务钩子、API 客户端或当前产品 CSS，不从产品 DOM/截图构造期望。公共壳由 ../page-visual-reference 1.0.2 提供（本家族是单页模块两段面包屑的修订依据页）。data.json 是明确的视觉协议样本：两集群概要、优先故障、告警与关联候选；非真实后端读取，未知请求由夹具按 501 拒绝。

设计先独立提交，之后才运行有效产品截图；基准修订须有独立设计/旧公共原语依据并记录版本，失败帧全部保留。必要安全扩展见 baseline.necessaryExtensions：真实角色壳、快照真实观测时间、UUID 稳定身份呈现、来源登记语义、账号弹层真实会话/密码策略语义、校验横幅真实策略文案、插值文案单文本节点（栅格一致性，见 topology 记录）。

构建（web/）：

    node_modules/.bin/vite build --config tests/v12/overview-security-reference/vite.config.mjs
