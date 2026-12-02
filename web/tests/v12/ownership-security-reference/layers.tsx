// Independently authored from frozen SL-124/341/342/343/434 and OWN-V01..06.
// No product components, hooks, CSS, DOM inspection or API requests.
import { Alert, Button, Checkbox, Drawer, Form, Input, Modal, Select, Space, Table } from 'antd';
import { pageVisualFixture as fixture } from '../page-visual-data.mjs';
import './layers.css';
const noop=()=>{};
const service=fixture.service;
const resourceOptions=[fixture.root,...fixture.neighbors].map(ref=>({value:ref.canonicalId,title:ref.canonicalId,label:`${ref.name}（${ref.kind} / ${ref.namespace||'集群级资源'}）`}));
const ownerOptions=[{value:fixture.owner.userId,title:fixture.owner.userId,label:fixture.owner.displayName}];
const resourceHref=(canonicalId:string)=>'/resources/detail?'+new URLSearchParams({clusterUid:fixture.identity.clusterUid,canonicalId});
function Note({children}:{children:React.ReactNode}){return <div className="v12-note"><svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/></svg><span>{children}</span></div>}
function OwnershipRows(){return <Table className="v12-table" size="middle" rowKey="serviceId" pagination={false} dataSource={[service]} columns={[
 {title:'服务 / 环境',render:()=>`${service.name} / ${service.environment}`},
 {title:'责任团队 / 人员',render:()=>`${service.team} / ${fixture.owner.displayName}`},
 {title:'资源',render:()=>service.resources.map(ref=><div key={ref.canonicalId}><a href={resourceHref(ref.canonicalId)}>{ref.name}</a></div>)},
 {title:'操作',render:()=><Space orientation="vertical" align="start" size={0}><Button size="small" type="text">编辑归属</Button><Button size="small" type="text">相关故障</Button></Space>}
 ]}/>}
function IncidentRows(){return <><Note>按当前服务归属读取已授权故障；归属变化不会改写原故障事实。</Note><Table className="v12-table" size="middle" rowKey="incidentId" pagination={false} dataSource={[fixture.incident]} columns={[
 {title:'故障',render:()=> <a href={'/events/incidents/'+fixture.incident.incidentId+'?clusterUid='+fixture.identity.clusterUid}>{fixture.incident.incidentId}</a>},
 {title:'严重度',render:()=> '未提供'},
 {title:'状态',render:()=> <span><span className="v12-status" data-tone="warning"><span aria-hidden>●</span>待处理</span></span>},
 {title:'最近更新',render:()=> '2026年12月2日 09:40:00 UTC+08:00'},
 {title:'操作',render:()=> <a href={'/events/incidents/'+fixture.incident.incidentId+'?clusterUid='+fixture.identity.clusterUid}>进入处理 →</a>}
 ]}/></>}
function Editor({state}:{state:string}){
 const editing=state!=='SL-343';
 const values=editing?{name:service.name,environment:service.environment,team:service.team,owners:[fixture.owner.userId],resources:service.resources.map(r=>r.canonicalId)}:{name:'',environment:'',team:'',owners:[],resources:[]};
 return <Modal open title={editing?'编辑服务归属':'登记业务服务'} width={660} centered keyboard={false} mask={{closable:false}} rootClassName="v12-layer-root v12-business-layer" onCancel={noop} footer={<><Button>取消</Button><Button type="primary">保存归属</Button></>}>
 <div><Form id="ownership-reference-form" layout="vertical" className="v12-business-form" onFinish={noop}>
 <Form.Item label="服务名称" htmlFor="ownership-reference-name"><Input id="ownership-reference-name" value={values.name} maxLength={128} onChange={noop}/></Form.Item>
 <Form.Item label="环境" htmlFor="ownership-reference-environment"><Input id="ownership-reference-environment" value={values.environment} maxLength={128} onChange={noop}/></Form.Item>
 <Form.Item label="责任团队" htmlFor="ownership-reference-team"><Input id="ownership-reference-team" value={values.team} maxLength={128} onChange={noop}/></Form.Item>
 <Form.Item label="负责人" htmlFor="ownership-reference-owner"><Select id="ownership-reference-owner" mode="multiple" value={values.owners} options={ownerOptions} optionFilterProp="label" onChange={noop}/></Form.Item>
 <Form.Item label="关联资源" htmlFor="ownership-reference-resources"><Select id="ownership-reference-resources" mode="multiple" value={values.resources} options={resourceOptions} optionFilterProp="label" onChange={noop}/></Form.Item>
 <Note>仅维护业务归属，不改变资源访问权限；技术关系与实测网络关系分别查看。</Note>
 <Checkbox checked={false} onChange={noop}>已核对目标、范围和变更内容。</Checkbox>
 {state==='SL-434'?<Alert type="error" showIcon title="请核对范围并勾选确认。"/>:null}
 </Form></div>
 </Modal>
}
export function OwnershipReferenceLayers({state}:{state:string}){
 if(!['SL-124','SL-341','SL-342','SL-343','SL-434'].includes(state))throw Error('Unknown ownership visual state');
 return <><Drawer open title={state==='SL-342'?'服务相关故障':'服务与资源归属'} width={540} keyboard={false} mask={{closable:false}} rootClassName="v12-layer-root v12-ownership-layer" onClose={noop} footer={state==='SL-342'?<Button>返回服务归属</Button>:<Button type="primary">登记服务</Button>}><div>{state==='SL-342'?<IncidentRows/>:<OwnershipRows/>}</div></Drawer>{['SL-341','SL-343','SL-434'].includes(state)?<Editor state={state}/>:null}</>
}
