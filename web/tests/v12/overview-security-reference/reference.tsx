// Independent static overview reference: no production imports, APIs, DOM reads or CSS harvesting.
import ReactDOM from "react-dom/client";
import { ConfigProvider, App, Button, Drawer, Modal, Space, Table, Tag } from "antd";
import zhCN from "antd/locale/zh_CN";
import { PageVisualReferenceShell, referenceTheme } from "../page-visual-reference/Shell";
import dataRaw from "./data.json";
const data = dataRaw as Record<string, any>;
import "./overview-design.css";

const state = new URLSearchParams(location.search).get("state") || "SL-006";
const clusterUid = state === "SL-097" ? "staging-north" : "prod-east";
const cluster = data.clusters.find((c: any) => c.clusterUid === clusterUid);
const overview = data.overview[clusterUid];
const findings = data.findings[clusterUid];
const noop = () => {};
const when = (value: string) =>
  new Intl.DateTimeFormat("zh-CN", {
    dateStyle: "medium",
    timeStyle: "medium",
    timeZone: "Asia/Shanghai",
  }).format(new Date(value)) + " UTC+08:00";
const hhmmss = (value: string) =>
  new Intl.DateTimeFormat("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
    timeZone: "Asia/Shanghai",
  }).format(new Date(value));
const day = (value: string) =>
  new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: "Asia/Shanghai",
  })
    .format(new Date(value))
    .replaceAll("/", "-");
const severityLabel = { critical: "严重", warning: "警告" } as Record<string, string>;
const stateLabel: Record<string, string> = {
  open: "未确认",
  acknowledged: "已确认",
  firing: "触发中",
  resolved: "已恢复",
};
const rcaLabel: Record<string, string> = {
  probable: "可能根因",
  confirmed: "已确认根因",
  inconclusive: "尚无定论",
};

function Dot({ tone, children }: { tone?: string; children: React.ReactNode }) {
  return (
    <span className="v12-tag" data-tone={tone}>
      <i aria-hidden="true" />
      {children}
    </span>
  );
}

function Metrics() {
  const cards = [
    {
      label: "当前告警",
      value: overview.counts.activeFinding,
      caption: "需要关注的触发中记录",
      to: "/events/alerts",
      icon: <path d="m12 3 10 18H2zM12 9v5M12 17h.01" />,
    },
    {
      label: "待处理故障",
      value: overview.counts.openIncident,
      caption: "未恢复、未关闭的故障",
      to: "/events/incidents",
      icon: (
        <>
          <rect x="3" y="7" width="18" height="14" rx="2" />
          <path d="M8 7V3h8v4M3 12h18M10 12v3h4v-3" />
        </>
      ),
    },
    {
      label: "授权可见资源",
      value: overview.counts.resource,
      caption: "当前集群内可访问的资源",
      to: "/resources",
      icon: <path d="m12 3 9 5-9 5-9-5zM3 12l9 5 9-5M3 16l9 5 9-5" />,
    },
    {
      label: "我的进行中调查",
      value: overview.counts.runningInvestigation,
      caption: "仅当前身份发起的调查",
      to: "/events/incidents",
      icon: <path d="m12 3 2.6 6.4L21 12l-6.4 2.6L12 21l-2.6-6.4L3 12l6.4-2.6z" />,
    },
  ];
  return (
    <section className="v12-overview-metrics">
      {cards.map((card: any) => (
        <div className="v12-overview-metric" key={card.label}>
          <span className="v12-overview-iconbox">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.55" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              {card.icon}
            </svg>
          </span>
          <div className="v12-overview-label">{card.label}</div>
          <div className="v12-overview-number">{card.value}</div>
          <div className="v12-overview-caption">{card.caption}</div>
          <div className="v12-overview-more">
            <button className="link">查看明细 →</button>
          </div>
        </div>
      ))}
    </section>
  );
}

function Page() {
  const alertTab = state === "SL-337" ? "状态时间线" : state === "SL-338" ? "原始数据" : "告警概况";
  const alert = findings[0];
  return (
    <div className="v12-overview-page">
      <header className="v12-page-head">
        <div>
          <div className="v12-kicker">工作空间 / {cluster?.displayName}</div>
          <h1>运行总览</h1>
          <p>聚焦当前异常，沿着资源与证据推进处理。</p>
        </div>
        <div className="v12-actions">
          <Button>刷新快照</Button>
        </div>
      </header>
      <div className="v12-overview-tools">
        <Button>授权集群汇总</Button>
      </div>
      <div className="v12-catalog-scope">
        <span>
          <i aria-hidden="true" />
          {cluster?.displayName}
        </span>
        <code>{clusterUid}</code>
        <span> / </span>
        <span>Asia/Shanghai · UTC+08:00</span>
        <span className="v12-scope-grow" />
        <span>快照 {when(overview.observedAt)}</span>
      </div>
      <Space wrap className="status-note">
        <span className="v12-status" data-tone="success">
          <span aria-hidden="true">●</span>
          最新观测
        </span>
        <span>观测：{when(overview.observedAt)}</span>
      </Space>
      <Metrics />
      <section className="v12-overview-card">
        <header className="v12-overview-card-head">
          <h2>优先处理的故障</h2>
          <div className="v12-overview-card-extra">
            <button className="link">全部故障 →</button>
          </div>
        </header>
        <table className="v12-overview-table">
          <thead>
            <tr>
              <th scope="col">故障 / 编号</th>
              <th scope="col">严重度</th>
              <th scope="col">处理状态</th>
              <th scope="col">根本原因分析</th>
              <th scope="col">发现时间</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody>
            {overview.priorityIncidents.map((incident: any) => (
              <tr key={incident.incidentId}>
                <td>
                  <strong>
                    <button className="link">{incident.title}</button>
                  </strong>
                  <div className="v12-overview-meta">
                    {incident.incidentId} · {incident.resourceName}
                  </div>
                </td>
                <td>
                  <Dot tone={incident.severity === "critical" ? "red" : "amber"}>
                    {severityLabel[incident.severity]}
                  </Dot>
                </td>
                <td>
                  <Dot tone={incident.state === "acknowledged" ? "blue" : undefined}>
                    {stateLabel[incident.state]}
                  </Dot>
                </td>
                <td>
                  <Dot tone={incident.rcaStatus === "probable" ? "amber" : undefined}>
                    {rcaLabel[incident.rcaStatus]}
                  </Dot>
                </td>
                <td>
                  {hhmmss(incident.startedAt)}
                  <div className="v12-overview-meta">{day(incident.startedAt)}</div>
                </td>
                <td>
                  <button className="link">进入处理 →</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="v12-overview-card-foot">
          <span>严重程度优先 · 当前授权集群</span>
          <span>故障状态与告警恢复分别记录</span>
        </div>
      </section>
      <div className="v12-overview-space">
        <section className="v12-overview-card">
          <header className="v12-overview-card-head">
            <h2>当前告警</h2>
            <div className="v12-overview-card-extra">
              <button className="link">进入告警列表 →</button>
            </div>
          </header>
          <table className="v12-overview-table">
            <thead>
              <tr>
                <th scope="col">告警 / 编号</th>
                <th scope="col">主资源</th>
                <th scope="col">严重度</th>
                <th scope="col">状态</th>
                <th scope="col">发生 / 恢复</th>
                <th scope="col">来源</th>
                <th scope="col">操作</th>
              </tr>
            </thead>
            <tbody>
              {findings.map((finding: any) => (
                <tr key={finding.findingId}>
                  <td>
                    <strong>{finding.title}</strong>
                    <div className="v12-overview-meta">{finding.findingId}</div>
                  </td>
                  <td>
                    <button className="link">{finding.resourceName}</button>
                    <div className="v12-overview-meta">{finding.namespace}</div>
                  </td>
                  <td>
                    <Dot tone={finding.severity === "critical" ? "red" : "amber"}>
                      {severityLabel[finding.severity]}
                    </Dot>
                  </td>
                  <td>
                    <Dot tone={finding.state === "firing" ? "red" : "green"}>
                      {stateLabel[finding.state]}
                    </Dot>
                  </td>
                  <td>
                    {hhmmss(finding.startsAt)}
                    <div className="v12-overview-meta">
                      {finding.resolvedAt ? day(finding.resolvedAt) : "尚未恢复"}
                    </div>
                  </td>
                  <td>{data.sourceLabels[finding.source]}</td>
                  <td>
                    <div className="v12-overview-row-actions">
                      <button className="v12-overview-quiet">详情</button>
                      <button className="link">{finding.incidentCode}</button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      </div>
      {state === "SL-119" ? (
        <Drawer
          open
          title="授权集群汇总"
          width={540}
          rootClassName="v12-layer-root v12-overview-layer"
          onClose={noop}
        >
          <div>
            <table className="v12-overview-table">
              <thead>
                <tr>
                  <th scope="col">集群</th>
                  <th scope="col">可见资源</th>
                  <th scope="col">当前告警</th>
                  <th scope="col">待处理故障</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {data.clusters.map((entry: any) => {
                  const summary = data.overview[entry.clusterUid];
                  return (
                    <tr key={entry.clusterUid}>
                      <td>{entry.displayName}</td>
                      <td>{summary.counts.resource}</td>
                      <td>{summary.counts.activeFinding}</td>
                      <td>{summary.counts.openIncident}</td>
                      <td>
                        <button className="link">进入集群</button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            <div className="v12-note">
              <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5">
                <circle cx="12" cy="12" r="9" />
                <path d="M12 11v6M12 7h.01" />
              </svg>
              <span>汇总仅包含当前身份授权范围，不提供跨集群批量命令。</span>
            </div>
          </div>
        </Drawer>
      ) : null}
      {["SL-120", "SL-337", "SL-338", "SL-339"].includes(state) ? (
        <Drawer
          open
          title={alert.title}
          width={540}
          rootClassName="v12-layer-root v12-overview-layer"
          onClose={noop}
          footer={
            <div className="v12-layer-footer">
              <Button type="primary">进入关联故障</Button>
              <Button>资源详情</Button>
              <Button>关联 / 纠正故障</Button>
            </div>
          }
        >
          <div>
            <div className="v12-overview-tabbar" role="tablist">
              {["告警概况", "状态时间线", "原始数据"].map((tab: any) => (
                <button
                  key={tab}
                  className={tab === alertTab ? "active" : ""}
                  role="tab"
                  aria-selected={tab === alertTab}
                >
                  {tab}
                </button>
              ))}
            </div>
            {alertTab === "告警概况" ? (
              <dl className="v12-key-values">
                <div><dt>编号</dt><dd>{alert.findingId}</dd></div>
                <div><dt>严重度</dt><dd><Dot tone="red">严重</Dot></dd></div>
                <div><dt>当前状态</dt><dd><Dot tone="red">触发中</Dot></dd></div>
                <div><dt>主资源</dt><dd><button className="link">{alert.resourceName}</button></dd></div>
                <div><dt>所属集群</dt><dd>{cluster?.displayName}</dd></div>
                <div><dt>命名空间</dt><dd>{alert.namespace}</dd></div>
                <div><dt>数据来源</dt><dd>{data.sourceLabels[alert.source]}</dd></div>
                <div><dt>首次发现</dt><dd>{day(alert.startsAt)} {hhmmss(alert.startsAt)}</dd></div>
                <div><dt>最近观测</dt><dd>{day(alert.observedAt)} {hhmmss(alert.observedAt)}</dd></div>
                <div><dt>恢复时间</dt><dd>{alert.resolvedAt ? when(alert.resolvedAt) : "尚未恢复"}</dd></div>
                <div><dt>关联故障</dt><dd><button className="link">{alert.incidentCode}</button></dd></div>
              </dl>
            ) : null}
            {alertTab === "状态时间线" ? (
              <div className="v12-overview-timeline">
                <div className="v12-overview-time-item">
                  <time>{hhmmss(alert.startsAt)}</time>
                  <h3>来源首次报告异常</h3>
                  <p>{data.sourceLabels[alert.source]}</p>
                </div>
              </div>
            ) : null}
            {alertTab === "原始数据" ? (
              <pre className="v12-overview-code">
                {JSON.stringify(
                  {
                    schemaVersion: "finding-envelope/v2",
                    findingId: alert.findingId,
                    clusterUid,
                    resourceCanonicalId: "k8s+v1://" + data.tenantId + "/" + clusterUid + "/core/Pod/demo-east-1",
                    severity: alert.severity,
                    state: alert.state,
                    startsAt: day(alert.startsAt) + " " + hhmmss(alert.startsAt),
                    resolvedAt: alert.resolvedAt,
                    source: data.sourceLabels[alert.source],
                  },
                  null,
                  2,
                )}
              </pre>
            ) : null}
          </div>
        </Drawer>
      ) : null}
      {state === "SL-339" ? (
        <Modal
          open
          centered
          width={660}
          title="关联告警与故障"
          footer={
            <div className="v12-layer-footer">
              <Button>取消</Button>
              <Button type="primary">保存关联</Button>
            </div>
          }
          keyboard={false}
          mask={{ closable: false }}
          rootClassName="v12-layer-root v12-overview-layer"
          onCancel={noop}
        >
          <div>
            <div className="v12-overview-field">
              <label>关联故障</label>
              <select aria-label="关联故障">
                {data.linkIncidents.map((incident: any) => (
                  <option key={incident.incidentId} value={incident.incidentId}>
                    {incident.title}
                  </option>
                ))}
              </select>
            </div>
            <div className="v12-overview-field">
              <label>关联或纠正原因</label>
              <textarea aria-label="关联或纠正原因" rows={3} />
            </div>
            <div className="v12-note">
              <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5">
                <circle cx="12" cy="12" r="9" />
                <path d="M12 11v6M12 7h.01" />
              </svg>
              <span>保留来源原始告警；同一故障聚合相关告警，不删除来源记录。</span>
            </div>
            <label className="v12-overview-check">
              <input type="checkbox" />
              <span>已核对目标、范围和变更内容。</span>
            </label>
          </div>
        </Modal>
      ) : null}
      {["SL-003", "SL-004", "SL-118"].includes(state) ? (
        <Modal
          open
          centered
          width={660}
          title={state === "SL-003" ? "我的账号" : "修改我的密码"}
          footer={
            state === "SL-003" ? (
              <div className="v12-layer-footer">
                <Button>修改密码</Button>
                <Button danger>退出登录</Button>
              </div>
            ) : (
              <div className="v12-layer-footer">
                <Button>取消</Button>
                <Button type="primary">保存密码</Button>
              </div>
            )
          }
          keyboard={false}
          mask={{ closable: false }}
          rootClassName="v12-layer-root v12-overview-layer"
          onCancel={noop}
        >
          {state === "SL-003" ? (
            <div>
              <dl className="v12-key-values">
                <div><dt>用户名</dt><dd>{data.loginName}</dd></div>
                <div><dt>姓名</dt><dd>{data.displayName}</dd></div>
                <div><dt>账号类型</dt><dd>平台内置账号</dd></div>
                <div><dt>运维操作员</dt><dd>已授权</dd></div>
                <div><dt>平台管理员</dt><dd>已授权</dd></div>
                <div>
                  <dt>可操作集群</dt>
                  <dd>{data.clusters.map((entry: any) => entry.displayName).join("、")}</dd>
                </div>
              </dl>
              <div className="v12-note v12-overview-note-gap">
                <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5">
                  <circle cx="12" cy="12" r="9" />
                  <path d="M12 11v6M12 7h.01" />
                </svg>
                <span>退出会撤销当前登录会话，不会取消后台任务。</span>
              </div>
            </div>
          ) : (
            <form className="v12-overview-stack">
              <div className="v12-overview-field">
                <label>当前密码</label>
                <input type="password" autoComplete="current-password" />
              </div>
              <div className="v12-overview-field">
                <label>密码</label>
                <input type="password" autoComplete="new-password" />
                <span className="v12-overview-hint">12～256 个字符。</span>
              </div>
              <div className="v12-overview-field">
                <label>确认密码</label>
                <input type="password" autoComplete="new-password" />
                <span className="v12-overview-hint">仅修改当前账号密码，不扩大角色与数据权限。</span>
              </div>
              {state === "SL-118" ? (
                <div className="v12-overview-form-error" role="alert">
                  密码须为 12～256 个字符
                </div>
              ) : null}
            </form>
          )}
        </Modal>
      ) : null}
    </div>
  );
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <ConfigProvider locale={zhCN} theme={{ token: referenceTheme }}>
    <App>
      <PageVisualReferenceShell route="/overview">
        <Page />
      </PageVisualReferenceShell>
    </App>
  </ConfigProvider>,
);
