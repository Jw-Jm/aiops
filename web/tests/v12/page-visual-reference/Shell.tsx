// Independent native-shell design fixture. Frozen common V1.2 geometry and
// SEC-V01 authorization chrome; no production component or stylesheet imports.
import type { ReactNode } from 'react';
import { Button, Select, Space, Tag } from 'antd';
import { AlertOutlined, BookOutlined, CloudServerOutlined, DashboardOutlined, DatabaseOutlined, LineChartOutlined, PlayCircleOutlined, RobotOutlined, SettingOutlined, SwapOutlined, LogoutOutlined } from '@ant-design/icons';
import './design.css';

export const referenceTheme={colorPrimary:'#5451d6',colorInfo:'#3974b9',colorSuccess:'#16836c',colorWarning:'#b97716',colorError:'#c94753',colorText:'#20263a',colorTextSecondary:'#788196',colorBgLayout:'#f5f6fa',colorBgContainer:'#ffffff',colorBorder:'#e8ebf2',colorBorderSecondary:'#eef0f5',colorInfoBg:'#eef5ff',colorInfoBorder:'#d7e6fb',colorWarningBg:'#fff6e7',colorWarningBorder:'#f0dfbc',colorErrorBg:'#fdf0f1',colorErrorBorder:'#f0cbd1',borderRadius:10,fontSize:13,lineHeight:1.65,fontFamily:'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif',controlHeight:36,wireframe:false};
const noop=()=>{};
const groups=[
 {label:'工作空间',role:'operator',items:[{name:'运行总览',icon:<DashboardOutlined/>,path:'/overview'},{name:'智能助手',icon:<RobotOutlined/>,path:'/assistant'}]},
 {label:'运行与处置',role:'operator',items:[
  {name:'资源管理',icon:<DatabaseOutlined/>,children:[['/resources','资源目录'],['/resources/topology','关系拓扑']]},
  {name:'监控与观测',icon:<LineChartOutlined/>,children:[['/observe/metrics','指标查询'],['/observe/logs','日志查询'],['/observe/network','网络观测'],['/observe/hardware','硬件健康']]},
  {name:'事件响应',icon:<AlertOutlined/>,children:[['/events/alerts','故障告警'],['/events/incidents','故障处理']]},
  {name:'运维作业',icon:<PlayCircleOutlined/>,children:[['/jobs/commands','命令执行'],['/jobs/inspections','巡检任务',false]]},
 ]},
 {label:'经验沉淀',role:'operator',items:[{name:'知识管理',icon:<BookOutlined/>,children:[['/knowledge/cases','故障案例',false],['/knowledge/runbooks','操作手册',false]]}]},
 {label:'平台配置',role:'platform_admin',items:[
  {name:'接入管理',icon:<CloudServerOutlined/>,children:[['/access/clusters','集群接入'],['/access/sources','数据来源'],['/access/models','模型服务'],['/access/readiness','接入状态']]},
  {name:'系统管理',icon:<SettingOutlined/>,children:[['/settings/permissions','用户与权限'],['/settings/policies','诊断策略'],['/settings/execution','命令执行配置'],['/settings/deployment','部署信息'],['/settings/audit','操作审计']]},
 ]},
] as {label:string,role:string,items:{name:string,icon:ReactNode,path?:string,children?:[string,string,boolean?][]}[]}[];
export function PageVisualReferenceShell({route,children,displayName='视觉验收账号',clusterUid='prod-east',clusterName='华东生产集群',roles=['operator','platform_admin']}:{route:string,children:ReactNode,displayName?:string,clusterUid?:string,clusterName?:string,roles?:string[]}){
 const access=route.startsWith('/access/')||route.startsWith('/settings/');
 const activePath=route.startsWith('/resources/detail')?'/resources':route;
 const current=groups.flatMap(g=>g.items.flatMap(i=>(i.children??[[i.path!,i.name]]).map(c=>({group:g.label,module:i.name,path:c[0],name:c[1]})))).find(i=>i.path===activePath);
 return <div className="app v12-shell">
  <aside className="v12-sider desktop-nav"><a className="v12-brand"><span className="v12-brand-mark"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><path d="m12 3 9 5-9 5-9-5zM3 12l9 5 9-5M3 16l9 5 9-5"/></svg></span><span className="v12-brand-text">智能运维平台</span></a>
   <nav className="v12-nav-scroll">{groups.filter(g=>roles.includes(g.role)).map(g=><div key={g.label}><div className="v12-nav-label">{g.label}</div>{g.items.map(i=>i.children?<details key={i.name} className="v12-nav-group" open={i.children.some(c=>c[0]===activePath)}><summary className="v12-nav-summary"><span>{i.icon}</span><span>{i.name}</span><span className="v12-nav-chevron">›</span></summary>{i.children.map(c=><a key={c[0]} className="v12-nav-link v12-nav-child" aria-current={c[0]===activePath?'page':undefined}><span className="v12-nav-dot"/><span>{c[1]}</span>{c[2]===false?<Tag style={{marginInlineStart:'auto',fontSize:10}}>未接入</Tag>:null}</a>)}</details>:<a key={i.name} className="v12-nav-link" aria-current={i.path===activePath?'page':undefined}><span>{i.icon}</span><span>{i.name}</span></a>)}</div>)}</nav>
   <div className="v12-nav-note">证据先行 · 人工授权<br/>Asia/Shanghai · UTC+08:00</div>
  </aside>
  <div className="v12-main-shell" style={{minWidth:0}}><header className="v12-header"><Space wrap><div className="v12-breadcrumb"><span>{current?.group} / </span>{current?.module && current?.module !== current?.name ? <span>{current?.module} / </span> : null}<strong>{current?.name}</strong></div><div>
   <div className="v12-scope"><span>运行集群</span><strong>{roles.includes('operator')?clusterName:'未选择'}</strong><code>{roles.includes('operator')?clusterUid:'无授权集群'}</code><Button size="small" type="text" icon={<SwapOutlined/>}>切换</Button></div>
   {access?<div className="v12-scope"><span>配置集群</span><Select size="small" value={clusterUid} options={[{value:clusterUid,label:clusterName}]} onChange={noop}/></div>:null}
  </div></Space><div className="v12-header-user"><Button type="text" className="subject">{displayName}</Button>{roles.map(role=><Tag key={role} title={role}>{role==='operator'?'运维操作员':'平台管理员'}</Tag>)}<a className="v12-account-link">账号安全</a><Button icon={<LogoutOutlined aria-hidden="true"/>}>退出</Button></div></header>
   <div className="v12-environment-strip"><span>平台内置账号 · 按当前授权访问</span><span>桌面端工作空间</span></div>
   <main id="main" className="main v12-main" tabIndex={-1}><Tag color="green">全功能授权有效</Tag>{children}</main>
   <footer className="v12-footer"><span>OPS · 正式数据工作台</span><span>确定性诊断 / 模型调查 / 人工操作独立记录</span></footer>
  </div>
 </div>;
}
