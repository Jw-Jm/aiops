# ARM64 原生五例回归（2026-11-29）

本轮指定的两处问题已修复并通过原生验收，见 [remaining-two-acceptance.json](remaining-two-acceptance.json)。完整五例为4/5，结论仍FAIL：zh-002/003/004/005通过；zh-001的附加建议已正确，但模型额外加入namespace分组，未满足冻结QueryIntent。原题、黄金值与评分不变，不把这项失败改判通过。

## 本轮修复

问数附加建议依据本轮成功的describe_analysis_dataset回执生成，只使用已声明的聚合与维度；明确聚合不返回单条明细。数字、Fact、授权范围和时间不改写，不再让模型把另一个聚合接口说成Incident明细。

Job API在分配Step之前可能因参数合同或授权返回403。这尚未执行来源读取，没有来源回执。调查器对此返回readExecuted=false、committedReceipt=false；不调用MCP、不伪造Step，也不将准入拒绝描述为日志来源失败。401、500、续期故障继续中止；原有丢失MCP回复的精确回执恢复路径保留。

最终答复校验把JOB_API/SOURCE失败码及HTTP失败陈述与本轮真实失败Step对应，不匹配则进入原有一次修复流程，仍不匹配就拒绝发布。合法“返回403条”等数量不当作HTTP错误。该校验覆盖明确错误码/HTTP陈述，不宣称能识别所有自然语言虚构。

## 本轮验证

- [frozen-python-tests.log](frozen-python-tests.log)：最终冻结源码152项通过，含原失败、准入前拒绝、真实来源失败、其他错误继续中止、中文错误码和合法数字反例。
- [scorer-tests.log](scorer-tests.log)：27项通过；评分器未变。
- [original-failure-regression.json](original-failure-regression.json)：旧第四轮两份已发布答复的离线反例，明确不是原生作业重跑。
- [observations.jsonl](observations.jsonl)：新原生五例共6轮，完整持久步骤及真实DeepSeek答复。Node例SOURCE_DEGRADED有实际execute_analysis_query失败Step，不再虚报403。两轮追问有新日志20条样例和11个趋势采样点，保留partial/截断/原生事件及关系缺口。
- [native-verification.json](native-verification.json)：最终制品摘要未变、数量与单点摘要匹配、Worker epoch1→2及7项授权矩阵通过；两项Go原生集成测试退出0。
- [report.json](report.json) 与 [reviews.json](reviews.json)：Codex agent复核，不是独立人工签署。五例最终4/5，问数QueryIntent额外namespace分组不合格，不能由数字3正确或复核替代。
- [pre-model-freeze-revision.json](pre-model-freeze-revision.json)：采集阶段发现合法数量误判边界，在所有用例派发之前修正并重新冻结Python，观测文件仍0字节；初版制品摘要/源码归档和测试保存在pre-model-freeze-01。所有最终问答使用同一最终冻结Python。

## 历史与范围

attempt-01至attempt-04保留各轮失败、摘要、逐项复核和清理记录；第四轮为3/5。旧2/5、3/5报告未改写，没有拼接其他轮次通过答复。

这是本机ARM64测试二进制和冻结Python源码，不是正式签名离线发布包。四个后端服务为Linux ARM64容器。五例业务输入使用显式受控Kubernetes协议及遥测夹具，执行真实数据库、授权、Worker、MCP和模型调用；另有真实OrbStack Service两轮读取及7项授权矩阵，不宣称五例均为生产故障采集。

[cleanup.json](cleanup.json)：临时运行容器、所属Kubernetes资源、临时制品及临时模型密钥已清理。受COMPLIANCE保护的Archive夹具停止并保留存储/身份，不声称磁盘零残留。仓库外用户模型配置保留。未提交Git、重建正式发布包或开展AMD64/KubeVirt/CDI/Trace/PyRCA/生产HA验收。

下一项单独问题：问数要求总数时，确保实际QueryIntent不擅自添加分组；修正后仍需原五例同制品回归，不能放宽黄金Intent。
