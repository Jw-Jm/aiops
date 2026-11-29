# ARM64 原生五例回归（2026-11-29）

当前专项尚未完成：第四轮自动行为检查5/5，Codex逐项复核最终3/5，质量结论FAIL。zh-003/004/005通过；zh-001建议混淆聚合与明细能力，zh-002虚报未发生的日志403读取。缺日志、缺关系和partial本身不是失败原因。见 [report.json](report.json)、[reviews.json](reviews.json) 及未改写的 [observations.jsonl](observations.jsonl)。复核类型agent，不是独立人工签署。

## 已落实的修复与验证

- Incident省略canonicalId的指标/日志查询收窄到绑定对象，再走原授权校验；实际回执保留目标UID。
- 依据真实回执生成数量/单点时间摘要；只读建议明确历史无分页、不能以延长保留解除截断、Node硬件映射和历史窗口前置。
- 历史/变更在完整文档层限制48KiB，为原64KiB工具预算保留封装空间。超限保留部分列表并标记partial/truncated，来源授权及摘要保留；无法保留授权材料时失败关闭。没有提高工具上限。
- [frozen-python-tests.log](frozen-python-tests.log)：冻结调查器源码141项通过；[scorer-tests.log](scorer-tests.log)：评分器27项通过；[go-race.log](go-race.log) 和 [connected-checks.log](connected-checks.log)：相关Go竞态、app、analytics、tools与合同通过。
- [native-verification.json](native-verification.json)：同一冻结制品6轮、单点元数据、实际计数摘要、Worker epoch1→2和7项授权矩阵验证。原五例问题/黄金/评分摘要不变。两项原生集成测试退出0，不能代替回答质量通过。

## 尝试记录

attempt-01：目标范围未收窄、分页建议错误，质量3/5。
attempt-02：范围已修复，历史窗口/保留建议错误，质量3/5。
attempt-03：完整回执超预算，多轮执行失败，质量3/5。
当前第四轮：完整回执问题已消除，两轮追问正常；聚合明细建议与虚报403仍使质量3/5。各轮原始记录、规则摘要、复核与清理回执分别保存，未拼接选取通过答案。

## 环境与范围

这是本机ARM64原生测试二进制和冻结Python源码，不是正式签名离线发布包。四个存储/密钥测试服务为Linux ARM64容器。五例业务输入为显式受控Kubernetes协议及遥测夹具，实际执行数据库、授权、Worker、MCP与DeepSeek模型调用；另有真实OrbStack Service两轮读取和7项授权矩阵。不宣称五例业务故障均来自真实生产采集。

[cleanup.json](cleanup.json)：四个临时运行容器、所属Kubernetes资源、临时制品和临时密钥已清理。COMPLIANCE Archive夹具按保护规则停止并保留存储/身份，不声称磁盘零残留。仓库外原始模型配置保留。未提交Git、重建正式发布包或开展AMD64/KubeVirt/CDI/Trace/PyRCA/生产HA验收。

后续仍需修复：所有附加建议依据真实接口能力；答复中的“已执行/失败代码”绑定本轮真实持久Step，不能接受模型自述。然后再以同一新制品重跑五例并复核，不改问题或放宽评分以获得5/5。
