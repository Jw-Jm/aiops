// Native field and layer contract, independently fixed before this group is captured.
import type {ReactNode} from 'react';
import {Button,Drawer,Input,Modal,Select} from 'antd';
const noop=()=>{};
function Field({label,help,children}:{label:string;help?:string;children:ReactNode}){return <div style={{display:'grid',gap:6}}><label style={{color:'#505a70',fontSize:12}}>{label}</label>{children}{help&&<span style={{color:'#788196',fontSize:11,lineHeight:1.7}}>{help}</span>}</div>}
function Note({children}:{children:ReactNode}){return <div className="v12-note"><svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/></svg><span>{children}</span></div>}
export function Layers({mode,incident,invalid}:{mode:string;incident:{incidentId:string;state:string;revision:number;resourceCanonicalId:string};invalid:boolean}){
 const kind=mode.replace('-invalid',''),nativeSubject='native:019a0000-0000-7000-8000-0000000000a1';
 if(['overview','claimed'].includes(kind))return null;
 const title=({case:'新建知识草稿',state:'更新故障处理状态',comment:'记录处理意见',task:'添加复盘待办',assign:'分派 / 转交故障'} as Record<string,string>)[kind];
 if(!title)return null;
 const stateOptions=incident.state==='open'?[['acknowledged','确认受理'],['mitigating','开始处置']]:incident.state==='resolved'?[['closed','关闭故障']]:[['mitigating','开始处置']];
 const footer=kind==='case'?<><Button>取消</Button><Button type="primary">保存草稿</Button></>:kind==='state'?<><Button>取消</Button><Button type="primary">保存状态</Button></>:null;
 const caseContent=`关联故障：${incident.incidentId}\n记录版本：${incident.revision}\n当前状态：${incident.state}\n资源：${incident.resourceCanonicalId}\n\n事实与证据\n请按引用版本核对。\n\n假设与缺口\n尚未验证的内容保持未知。\n\n处置与恢复验证\n请人工补充结果，不以退出码代替业务恢复。`;
 return <Modal open centered width={660} title={title} rootClassName="v12-layer-root" keyboard={false} mask={{closable:false}} footer={footer}><div>
 {kind==='case'?<><Field label="标题"><Input value={`故障 ${incident.incidentId} · 案例`} onChange={noop} maxLength={160}/></Field><Field label="内容摘要"><Input value={`关联故障 ${incident.incidentId}，结论与恢复情况待核对。`} onChange={noop} maxLength={500}/></Field><Field label="正文与适用边界"><Input.TextArea value={caseContent} onChange={noop} rows={12} maxLength={16000}/></Field><Note>保存为故障案例草稿 v1。请核对事实、固定证据版本与恢复情况。</Note></>:kind==='state'?<><Field label="目标状态"><select defaultValue={stateOptions[0][0]}>{stateOptions.map(([value,label])=><option key={value} value={value}>{label}</option>)}</select></Field><Field label="处理说明"><Input.TextArea value="" onChange={noop} rows={3} maxLength={1000} placeholder="填写本次状态变更的处理说明"/></Field><Note>告警恢复由来源观测决定。仅在已恢复后关闭故障；本次变更绑定当前记录版本。</Note>{invalid&&<p role="alert" className="v12-error">请选择允许的目标状态并填写处理说明。</p>}</>:<form style={{display:'grid',gap:14}}>
 {kind==='assign'?<><Field label="处理人"><Input placeholder="接手人的账号主体（需具备该故障的处理权限）" maxLength={256} value="" onChange={noop}/></Field><Field label="分派或转交原因"><Input.TextArea rows={3} maxLength={1000} value="" onChange={noop}/></Field><Note>转交只更换处理人，不改变故障状态与恢复事实；接手人须具备当前故障范围的处理权限。</Note></>:kind==='comment'?<><Field label="处理意见"><Input.TextArea rows={4} maxLength={4000} value="" onChange={noop}/></Field><Field label="业务影响" help="留空沿用最近一次评估；填写后作为当前业务影响展示。"><Input maxLength={1000} value="" onChange={noop}/></Field>{invalid&&<p role="alert" className="v12-error">请填写处理意见后保存。</p>}</>:<><Field label="复盘待办"><Input.TextArea rows={3} maxLength={200} value="" onChange={noop}/></Field><Field label="责任人" help="默认当前处理人；填写其他主体时需具备该故障的处理权限。"><Input maxLength={256} value={nativeSubject} onChange={noop}/></Field></>}
 <Button type="primary" htmlType="submit" disabled={kind!=='comment'}>保存记录</Button></form>}
 </div></Modal>
}
