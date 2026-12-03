// Independent declared-data reference. No production imports or API requests.
import ReactDOM from "react-dom/client";
import { App, Button, ConfigProvider, Drawer, Modal, Space, Table, Typography } from "antd";
import zhCN from "antd/locale/zh_CN";
import { PageVisualReferenceShell, referenceTheme } from "../page-visual-reference/Shell";
import { NativeAccountReference } from "../page-visual-reference/Account";
import { fixture as f } from "../ownership-security-reference/fixture";
import { ResourcesReferenceCatalog } from "./catalog";
import "./design.css";
const state=new URLSearchParams(location.search).get("state")||"SL-008";
const denied=["SL-096","SL-328","SL-433"].includes(state);
const noop=()=>{};
const when=(value:unknown)=>new Intl.DateTimeFormat("zh-CN",{dateStyle:"medium",timeStyle:"medium",timeZone:"Asia/Shanghai"}).format(new Date(String(value)))+" UTC+08:00";
function Pill({value}:{value:string}){return <span><span className="v12-status" data-tone={["normal","fresh"].includes(value)?"success":"warning"}><span aria-hidden>●</span>{value==="normal"?"正常":value==="abnormal"?"异常":value==="fresh"?"最新观测":"未知"}</span></span>}
function Note({children}:{children:React.ReactNode}){return <div className="v12-note"><svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/></svg><span>{children}</span></div>}
function Denial(){return <div className="v12-denied-page"><header className="v12-page-head"><div><h1>访问范围受限</h1><p>角色权限分别授予，平台管理员不自动获得运维数据权限。</p></div></header><section className="v12-surface"><div className="v12-surface-head"><h2>需要运维操作员权限</h2></div><div className="v12-denied-body"><svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="10" cy="10" r="6"/><path d="m15 15 6 6"/></svg><strong>当前身份没有此功能权限</strong><p>请使用账户菜单退出后，以拥有对应授权的平台账号登录。</p><Button type="primary">查看当前身份</Button></div></section></div>}
function Layers(){const nodes=[f.root,f.neighbors[0]];return <>
{state==="SL-043"&&<Modal open centered width={920} title="资源对比" footer={null} keyboard={false} mask={{closable:false}} onCancel={noop} rootClassName="v12-layer-root v12-resource-comparison-layer"><div><Space wrap className="status-note"><Pill value="fresh"/><span>观测：{when(f.root.lastObservedAt)}</span></Space><Table className="v12-table" size="middle" pagination={false} rowKey="field" dataSource={[
{field:"类型",values:nodes.map(n=>n.kind)},
{field:"状态",values:nodes.map(n=>n.attributes.health)},
{field:"命名空间",values:nodes.map(n=>n.namespace||"集群级资源")},
{field:"资源 UID",values:nodes.map(n=>n.stableId)},
{field:"来源",values:nodes.map(n=>n.sourceRefs.join(", "))},
{field:"最近观测",values:nodes.map(n=>when(n.lastObservedAt))},
{field:"规范资源标识",values:nodes.map(n=>n.canonicalId)}
]} columns={[{title:"字段",dataIndex:"field"},...nodes.map((n,index)=>({title:n.name,key:n.canonicalId,render:(_:unknown,row:{field:string;values:unknown[]})=>row.field==="状态"?<Pill value={String(row.values[index])}/>:<Typography.Paragraph className="full-text" copyable={{text:String(row.values[index])}}>{String(row.values[index])}</Typography.Paragraph>}))]}/><p className="muted">只对比同次授权读取的静态投影字段，不将不同资源的指标或证据混合计算。</p></div></Modal>}
{state==="SL-125"&&<Drawer open width={540} title={f.root.name} keyboard={false} mask={{closable:false}} onClose={noop} rootClassName="v12-layer-root v12-resource-quick-layer" footer={<div className="v12-layer-footer"><a><Button type="primary">进入资源详情</Button></a><a><Button>发起排查</Button></a><a><Button>查看关系</Button></a></div>}><div><div className="v12-resource-quick-tags"><Pill value={String(f.root.attributes.health)}/><span className="v12-tag">{f.root.kind}</span></div><div className="v12-resource-quick-rule"/><dl className="v12-key-values">{Object.entries({所属集群:"华东生产集群",命名空间:f.root.namespace,"资源 UID":f.root.stableId,唯一资源标识:f.root.canonicalId,数据来源:f.root.sourceRefs.join(" / "),最近观测:when(f.root.lastObservedAt)}).map(([label,value])=><div key={label}><dt>{label}</dt><dd>{label.includes("UID")||label==="唯一资源标识"?<span className="v12-mono">{value}</span>:value}</dd></div>)}</dl><div className="v12-resource-quick-note"><Note>资源关系表示关联与依赖，不能单独证明因果。</Note></div><details className="v12-resource-quick-extra"><summary>查看安全投影元数据</summary></details></div></Drawer>}
{["SL-328","SL-433"].includes(state)&&<NativeAccountReference password={state==="SL-433"} loginName="visual-fixture" displayName="视觉验收账号" roles={["platform_admin"]} clusters={[]}/>}
</>}
ReactDOM.createRoot(document.getElementById("root")!).render(<ConfigProvider locale={zhCN} theme={{token:referenceTheme}}><App><PageVisualReferenceShell route="/resources" roles={denied?["platform_admin"]:["operator","platform_admin"]}>{denied?<Denial/>:<ResourcesReferenceCatalog/>}</PageVisualReferenceShell><Layers/></App></ConfigProvider>);
