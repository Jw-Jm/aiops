# 资源详情四态页面验收

本轮仅页面，不部署、不制包、不执行外部来源测试。实际生产 router/AppShell/ResourceDetailPage 由本地 Vite 加载；原生身份、范围、license、资源、业务服务、事件 API 为明确的视觉协议夹具，不是实际登录、真实授权/采集或后端集成验收。没有以产品组件充当参考。

最终为 `attempt-06/pixel-comparison.json`：安全扩展基准1.0.2，四态主帧4/4、三个底部补充帧3/3均为0不同像素；1440×960/DPR1、同Chrome、zh-CN/Asia-Shanghai、0遮罩0容差。重复捕获字节一致；产品独侧SVG边线红色变异产生964个差异像素，参考不变0像素；执行前后参考源文件摘要一致，参考API调用为0。

滚动两侧一致：SL028页面1322px、SL192页面1222px、SL193页面960px无溢出、SL194页面1173px；viewport为960px。捕获器对任意一侧页面溢出均补底部帧，未裁剪/重采样。四态没有打开层，因此layers为空；独立交互检查实际打开邻居抽屉记录client540×835、scroll540×835，无溢出，不把该附加抽屉列作四态像素通过。

`attempt-06/raw-original-comparison.json` 单独保留未修改原始演示原型的全帧诊断：原型四态均不等于当前原生/真实合同页面，差异分别440822、650723、453831、618864像素。原型账户/演示壳、演示OOM摘要、事件演示字段和原生状态/时间/业务归属及来源说明的差异不能伪造消失；原型HTML/CSS前后摘要一致。这不是“原始演示页面整页0差异”结论。

## 设计与实现

独立参考先提交冻结：4a7413bc；1.0.1词义修正3b5b3edf在产品视觉修改/首次捕获前，按既有公开状态词义修fresh/critical/firing，缺严重度明确未知。首次捕获attempt02为0/4，保留原始截图。经root审定，1.0.2补齐遗漏的任务前公共metadata/full-text/pagination及范围控件规则，使用独立Intl标准API遵守既有显式时区协议，并从冻结platform.css恢复表格/muted样式；来源逐项记录于baseline，未从DOM测量写回金图、未修改共同Shell或容差。commit6e3f0ba0在本轮后续产品修正前冻结新参考。

产品只修改详情页及其局部CSS：原型原生tabbar、基本/状态卡片、清楚可展开的完整覆盖元数据、三项已实现的工作台入口、实际合同事件字段。canonical/cluster前置核对、刷新失败隐藏旧对象、独立事件查询/分页、业务服务摘要保留。缺失的incident严重度只显示明确未知，不虚构严重度、标题或根因。

SL192为详情专属SVG，原型800×350、根400/170与四邻居坐标；按实际nodes/edges渲染，不动全页Cytoscape和旧tab=graph高级查询。更多节点按稳定身份分带全部保留，清楚提示密度，列表仍可用；鼠标、键盘、放大缩小、拖移重置及邻居新读保留。320像素的最后差异来自相同元数据句子分段文本节点的字体绘制，产品改为单一完整文本，不改预期图像。缺severity的未知占位颜色按设计落实。attempt03/04为2/4，attempt05/06为4/4，均保留。

## 验证

- `unit-final.log`：原ResourceDetail范围/身份/迟到/错误/深链/分页等11项加全节点布局反例，共12项通过；不是只测试截图结构。
- `tsc-final.log`：类型检查通过。
- `browser-interactions.json`：实际生产页面在协议夹具下验证全部5节点/4边、缩放/拖移重置、键盘邻居详情链接绑定准确canonical/cluster、三工作台链接精确身份、403刷新清除旧身份与AI入口；0页面异常、0未处理API。

复跑（源码根目录，node依赖使用本机已有版本，不下载）：

```sh
# 终端1，在web中启动本地Vite（端口可替换）
node node_modules/vite/bin/vite.js --host 127.0.0.1 --port 18381 --strictPort
# 终端2，在未修改的ui-handoff/ops-platform-v1.2-20261020目录只读服务原型
python3 -m http.server 18382 --bind 127.0.0.1
# 回到源码根目录，OUTPUT必须是不存在的新目录，失败尝试不可覆盖
node web/tests/v12/detail-pixels.mjs http://127.0.0.1:18381 OUTPUT
python3 web/tests/v12/compare-page-pixels.py OUTPUT --expected SL-028 SL-192 SL-193 SL-194
node web/tests/v12/detail-original-diagnostic.mjs OUTPUT http://127.0.0.1:18382
python3 web/tests/v12/detail-original-diagnostic.py OUTPUT
node web/tests/v12/detail-interactions.mjs http://127.0.0.1:18381 INTERACTIONS_JSON
```

未宣称完整项目视觉、真实后端/硬件、发布包、ARM64安装或主环境通过。KubeVirt/CDI及既有延期项没有恢复。
