// Independent native-account security adaptation, based on the already shipped
// de931854 public account fields and password constraints, not runtime DOM.
import { Button, Form, Input, Modal } from "antd";
import "./account-design.css";
const noop = () => {};
export function NativeAccountReference({ password = false, invalid = false, loginName, displayName, clusters, roles = ["operator", "platform_admin"] }: { password?: boolean; invalid?: boolean; loginName: string; displayName: string; clusters: string[]; roles?: string[] }) {
  const [form] = Form.useForm();
  return <Modal open centered width={660} title={password ? "修改我的密码" : "我的账号"} keyboard={false} mask={{closable:false}} onCancel={noop} rootClassName="v12-layer-root reference-native-account" footer={password ? <><Button>取消</Button><Button type="primary">保存密码</Button></> : <><Button>修改密码</Button><Button danger>退出登录</Button></>}>
    <div>{password ? <Form form={form} layout="vertical" requiredMark={false} initialValues={invalid?{password:"short"}:{}}>
      <Form.Item name="currentPassword" label="当前密码" validateStatus={invalid?"error":undefined} help={invalid?"请输入当前密码":undefined} rules={[{required:true,message:"请输入当前密码"}]}><Input type="password" autoComplete="current-password"/></Form.Item>
      <Form.Item name="password" label="密码" validateStatus={invalid?"error":undefined} help={invalid?"密码须为 12～256 个字符":undefined} extra="12～256 个字符。" rules={[{required:true,message:"请输入新密码"},{validator:(_,value) => !value || (Array.from(value).length>=12 && Array.from(value).length<=256) ? Promise.resolve() : Promise.reject(new Error("密码须为 12～256 个字符"))}]}><Input type="password" autoComplete="new-password"/></Form.Item>
      <Form.Item name="confirmPassword" label="确认密码" validateStatus={invalid?"error":undefined} help={invalid?"请确认新密码":undefined} rules={[{required:true,message:"请确认新密码"}]}><Input type="password" autoComplete="new-password"/></Form.Item>
      <p className="v12-first-password-note">仅修改当前账号密码，不扩大角色与数据权限。</p>
    </Form> : <><dl className="v12-key-values">{Object.entries({用户名:loginName,姓名:displayName,账号类型:"平台内置账号",运维操作员:roles.includes("operator")?"已授权":"未授权",平台管理员:roles.includes("platform_admin")?"已授权":"未授权",可操作集群:roles.includes("operator")?clusters.join("、"):"未授予运维数据权限"}).map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl><div className="v12-note"><svg aria-hidden viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5"><circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7h.01"/></svg><span>退出会撤销当前登录会话，不会取消后台任务。</span></div></>}</div>
  </Modal>;
}
