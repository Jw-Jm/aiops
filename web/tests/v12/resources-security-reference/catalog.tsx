import {cloneElement, type ReactElement} from 'react';
// Independent resource-catalog background: declared visual data plus frozen
// V1.2 card/table/field tokens. No product page or runtime helper imports.
import { Alert, Button, Empty, Input, Select, Space, Table, Typography } from 'antd';
import { fixture as f } from '../ownership-security-reference/fixture';
import '../ownership-security-reference/catalog.css';
const noop=()=>{};
const state=new URLSearchParams(location.search).get('state')||'SL-008';
const allRows=[f.root,...f.neighbors];
const rows=state==='SL-098'?[]:state==='SL-298'?allRows.filter(n=>n.attributes.health==='abnormal'):allRows;
const chosen=state==='SL-043'?allRows.slice(0,2).map(n=>n.canonicalId):[];
const href=(id:string)=>'/resources/detail?'+new URLSearchParams({clusterUid:f.identity.clusterUid,canonicalId:id});
const observed='2026年12月2日 09:40:00 UTC+08:00';
function Field({label,children}:{label:string,children:React.ReactNode}){const names:Record<string,string>={'搜索资源':'q','资源领域':'domain','命名空间':'namespace','健康状态':'health','资源类型':'kind','名称':'name','标签（key=value）':'label','排序':'sort','运行集群':'cluster'};const id='resource-'+names[label];return <div className="filter"><label htmlFor={id}>{label}</label>{cloneElement(children as ReactElement<{id:string}>,{id})}</div>}
function Pill({value}:{value:string}){const tone=['normal','fresh'].includes(value)?'success':'warning';return <span><span className="v12-status" data-tone={tone}><span aria-hidden>●</span>{{normal:'正常',abnormal:'异常',unknown:'未知',fresh:'最新观测'}[value]??value}</span></span>}
export function ResourcesReferenceCatalog(){return <div className="v12-ownership-catalog">
 <header className="v12-page-head"><div><h1>资源目录</h1><p>以资源身份为中心查看状态、关系、告警与观测。</p></div><div className="v12-actions"><Space><Button disabled={state==='SL-098'}>导出当前结果</Button><Button>刷新</Button></Space></div></header>
 <div className="v12-catalog-tools"><Button>服务与责任归属</Button><a href="/resources/topology?clusterUid=prod-east"><Button>关系拓扑</Button></a></div>
 <div className="v12-catalog-scope"><span>华东生产集群</span><code>prod-east</code><span> / </span><span>Asia/Shanghai · UTC+08:00</span></div>
 <section className="section"><header className="v12-catalog-card-head"><h2>授权资源</h2></header>
 {state==='SL-298'&&<Alert type="info" title="助手快照口径：resources 计数 1（读取于 2026-12-02T01:40:00Z）。" action={<Button>退出下钻，查看当前列表</Button>} description="原查询范围和筛选保持约束，页面筛选只会进一步收紧。以下是当前授权范围内的实时投影（范围摘要 sha256:visual），可能与快照计数不同；快照与列表不视为同一结果。"/>}
 {state==='SL-043'&&<Space className="status-note"><span>已选择 2 项</span><Button>对比资源</Button><Button>取消选择</Button></Space>}
 <div className="v12-catalog-toolbar"><div className="filters">
<Field label="搜索资源"><Input type="search" maxLength={256} placeholder="资源名称、类型或 UID" value={state==='SL-098'?'没有匹配':''} onChange={noop}/></Field>
 <Field label="资源领域"><Select allowClear placeholder="全部领域" options={[{value:'hardware',label:'硬件'},{value:'kubernetes',label:'Kubernetes'},{value:'network',label:'网络'},{value:'storage',label:'存储'}]} onChange={noop}/></Field>
 <Field label="命名空间"><Select allowClear showSearch optionFilterProp="label" placeholder="全部授权命名空间" options={[{value:'commerce',label:'commerce'},{value:'__cluster__',label:'集群级资源'}]} onChange={noop}/></Field>
 <Field label="健康状态"><Select value={state==='SL-298'?'abnormal':undefined} allowClear placeholder="全部状态" options={[{value:'normal',label:'正常'},{value:'abnormal',label:'异常'},{value:'unknown',label:'未知'},{value:'degraded',label:'已降级'}]} onChange={noop}/></Field>
 <Field label="资源类型"><Select allowClear showSearch optionFilterProp="label" placeholder="全部类型" options={['Pod','Deployment','Node','Service','EndpointSlice'].map(value=>({value,label:value}))} onChange={noop}/></Field><Button type="primary">筛选</Button><Button type="text">重置</Button>
 </div></div>
 <details className="v12-catalog-advanced"><summary>更多筛选</summary><div className="filters"><Field label="运行集群"><Select value="prod-east" options={[{value:'prod-east',label:'华东生产集群 · prod-east'}]} showSearch optionFilterProp="label" onChange={noop}/></Field><Field label="名称"><Input allowClear value="" onChange={noop}/></Field><Field label="标签（key=value）"><Input allowClear value="" onChange={noop}/></Field><Field label="排序"><Select value="name" options={[{value:'name',label:'名称'},{value:'kind',label:'资源类型'},{value:'updatedAt',label:'更新时间'}]} onChange={noop}/></Field><Button>升序</Button></div></details>
 {state==='SL-098'?<Empty description="当前筛选范围没有正式数据"/>:<><div className="v12-catalog-observation"> <Space wrap className="status-note"><Pill value="fresh"/><span>观测：{observed}</span></Space></div>
 <Table className="v12-table" size="middle" rowKey="canonicalId" rowSelection={{selectedRowKeys:chosen}} expandable={{expandedRowRender:()=> <div/>}} pagination={false} scroll={{x:940}} dataSource={rows} columns={[
 {title:<button className="link">资源名称 ↕</button>,dataIndex:'name',width:230,render:(_,row)=><><a href={href(row.canonicalId)}>{row.name}</a><div className="muted">{row.stableId}</div></>},
 {title:'类型 / 领域',render:(_,row)=><>{row.kind}<div className="muted">k8s</div></>},
 {title:'健康状态',width:160,render:(_,row)=><Pill value={row.attributes.health}/>},
 {title:'命名空间',render:(_,row)=>row.namespace||'集群级资源'},
 {title:'来源 / 最近观测',width:200,render:(_,row)=><><Typography.Paragraph className="full-text" copyable={{text:row.sourceRefs.join(', ')}}>{row.sourceRefs.join(', ')}</Typography.Paragraph><div className="muted">{observed}</div></>},
 {title:'操作',render:(_,row)=><Space><button className="link">速览</button><a href={href(row.canonicalId)}>详情</a></Space>}
 ]}/>
 <div className="pagination"><span className="muted">{`本页 ${rows.length} 条 · 当前授权匹配 ${rows.length} 条`}</span><Space><label>每页 <select value={10} onChange={noop}>{[5,10,20,50].map(n=><option key={n} value={n}>{n} 条</option>)}</select></label><Button disabled>回到第一页</Button><Button disabled>下一页</Button></Space></div>
 </>}
 </section>
 <details className="v12-implementation"><summary>功能实现范围说明</summary><p>导出仅包含本页资源的重新授权投影，不代表全部匹配结果；选择 2 至 4 个本页资源可对比静态字段。</p><p>类型和命名空间候选来自当前授权范围的完整资源投影，不受本页或筛选条件限制；不代表来源完整覆盖。</p></details>
 </div>}
