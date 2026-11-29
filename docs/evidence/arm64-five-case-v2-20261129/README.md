# ARM64 原生五例回归（2026-11-29）

第六轮按未变更的 expected-behavior/v2 标准，自动检查与 Codex agent 逐项复核均通过，五例最终 **5/5 PASS**。见 [report.json](report.json)、[reviews.json](reviews.json)、[observations.jsonl](observations.jsonl)。这是五个冻结场景的结论，不是总体准确率或生产准入；复核明确为agent，不是独立人工签署。

## 总数查询修复

原第五轮4/5失败是额外加入namespace维度。现在从本轮已提交上下文的当前问题识别明确的总数请求，“最多50组”和“按数量降序”不会被当作分组要求。显式分组、趋势、对比、平均值及混合请求不套用总数约束。

模型工具Schema将明确总数请求限定为aggregate与空dimensions。实际调用先按原Schema校验，再在分配Step之前清除多余维度及无意义的dimension排序；保留数据集、指标、过滤条件、时间、数量排序及limit。分配、argsDigest、MCP执行和持久回执使用同一份规范化参数，没有在评分阶段改写Intent。该识别器处理已覆盖的明确请求，不宣称完整自然语言解析。

[ungrouped-total-acceptance.json](ungrouped-total-acceptance.json)：实际Intent为incidents.records/aggregate、dimensions=[]、limit=50，Incident总数3，原30分钟、namespace、数量降序及Fact通过。答复明确为总数，不再声称namespace分组；附加建议仍依据真实数据集定义，明确聚合不返回明细。

## 验证与复核

- [frozen-python-tests.log](frozen-python-tests.log)：最终冻结调查器170项通过，含总数/返回上限/排序、保留显式分组与趋势、原Schema非法输入仍拒绝、调用前规范化、参数不变性等反例。
- [scorer-tests.log](scorer-tests.log)：27项通过，评分器、原题与黄金摘要未改。
- [ungrouped-total-regression.json](ungrouped-total-regression.json)：第五轮原始失败参数的离线回归，明确是模拟调用，不计为原生取证。
- [native-verification.json](native-verification.json)：最终制品摘要未变、6轮答复的数量/单点摘要匹配、历史采集与Worker epoch1→2、7项授权矩阵通过。两项Go原生集成测试退出0，另有真实OrbStack Service两轮读取。
- 三例诊断继续保留partial、来源缺口、历史截断、原生事件时间或关系缺口；追问实际取得20日志样例、11个重启增量采样点，未把样例当总量或采样零当全窗口结论。
- zh-002主段和真实Step均为logs.records aggregate失败SOURCE_DEGRADED。复核记录了假设缺口中笼统称samples失败的一处非阻断措辞不精确；它不证明额外执行过samples，也未用于建立根因或增加成功证据。原答复未改写，详见reviews.json。

## 历史、环境与边界

attempt-01至attempt-05保留各轮原始失败、摘要、复核及清理记录；第五轮4/5、旧2/5和3/5均未改写，没有拼接不同轮次的通过答复。

这是本机ARM64原生测试二进制和冻结Python源码，不是正式签名离线发布包。四个后端服务为Linux ARM64容器。五例使用显式受控Kubernetes协议及遥测夹具，真实执行数据库、授权、Worker、MCP和模型调用；不宣称五例业务故障全部来自生产采集。

[cleanup.json](cleanup.json)：临时运行容器、所属Kubernetes资源、临时制品及临时模型密钥已清理，当前上下文orbstack。受COMPLIANCE保护的Archive夹具停止并保留存储/身份，不声称磁盘零残留；仓库外用户模型配置保留。

本轮关闭总数分组缺陷和冻结五例质量回归。其余真实场景、全片视觉、正式模型准入与签名发布包仍按项目总账推进；未提交Git、重建发布包或恢复AMD64/KubeVirt/CDI/Trace/PyRCA/生产HA延期项。
