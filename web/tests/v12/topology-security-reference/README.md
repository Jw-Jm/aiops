# 关系拓扑：独立视觉参考（本批新增）

原始设计取自冻结的 V1.2 SL-009/126/127，hash 在 baseline.json。桌面画布 1440×960、DPR1、zh-CN、Asia/Shanghai、同一 Chrome。原始演示全帧诊断（docs/evidence/ui-1to1-20261203/original-diagnosis）与本独立参考逐像素结果分开记录。

reference.tsx 是独立静态 React/AntD 页面，不导入 web/src、业务钩子、API 客户端或当前产品 CSS，不从产品 DOM/截图构造期望。关系图不是产品 Cytoscape canvas 的截图或 DOM 派生：节点盒 176×58、圆角 8、中心 (400,170) 与四槽位 (180,70)/(620,70)/(180,265)/(620,265)、直线中点到中点边均来自原型 SVG 标记本身（extraction 记录于 baseline.geometry）。产品侧将按同一确定性几何以 SVG 渲染并保留点击、缩放、重置交互。data.json 是明确的视觉协议样本：15 个根候选、5 节点 4 边邻居图、抽屉明细；非真实后端读取，未知请求由夹具按 501 拒绝。

设计先独立提交，之后才运行有效产品截图。基准修订均需独立原设计/旧公共原语依据，而非按像素失败扩大容差；失败帧全部保留。

必要安全扩展（详见 baseline.necessaryExtensions）：真实角色壳、图修订摘要行、快照文本用真实观测时间、来源以登记标识呈现、列表视图关系说明由真实边类型映射；原型的演示页脚/演示丝带由壳的正式语义替代。

构建/执行（仓库根 web/）：

    node_modules/.bin/vite build --config tests/v12/topology-security-reference/vite.config.mjs

比较协议与驱动见 ../batch2-page-pixels.mjs 与批次 README（docs/evidence/ui-1to1-20261203/README.md）。
