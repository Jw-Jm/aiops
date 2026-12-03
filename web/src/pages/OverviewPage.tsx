import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, Button, Drawer, Space } from "antd";
import { Link, useNavigate } from "react-router-dom";
import { useOperationalCluster } from "../app/ClusterContext";
import { getOverview, getFindings } from "../api/generated/platform";
import { checked, requestOptions } from "../api/client";
import { PageHeading } from "../components/PageHeading";
import { QueryState } from "../components/QueryState";
import { EnvelopeMeta } from "../components/EnvelopeMeta";
import { record, text, list, displayTime } from "../components/data";
import { StatusPill, Note } from "../components/v12/primitives";
import { V12Drawer } from "../components/v12/Layer";
import { AlertLinkDialog } from "../features/collab/AlertLinkDialog";

// 原型布局的状态列映射：未知值按原词/未知呈现，不虚构语义。
const severityLabel: Record<string, string> = {
  critical: "严重",
  warning: "警告",
  info: "提示",
};
const incidentStateLabel: Record<string, string> = {
  open: "未确认",
  acknowledged: "已确认",
  investigating: "调查中",
  mitigating: "处置中",
  resolved: "已恢复",
  closed: "已关闭",
  suppressed: "暂时屏蔽",
};
const rcaLabel: Record<string, string> = {
  probable: "可能根因",
  confirmed: "已确认根因",
  inconclusive: "尚无定论",
};
const findingStateLabel: Record<string, string> = {
  firing: "触发中",
  resolved: "已恢复",
};
const sourceLabels: Record<string, string> = {
  "kubernetes-east": "Kubernetes Event",
  "inspection-east": "Inspection",
};
const hhmmss = (value: string) => {
  const time = Date.parse(value);
  return Number.isFinite(time)
    ? new Intl.DateTimeFormat("zh-CN", {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
        hour12: false,
        timeZone: "Asia/Shanghai",
      }).format(new Date(time))
    : "未知";
};
const day = (value: string) => {
  const time = Date.parse(value);
  return Number.isFinite(time)
    ? new Intl.DateTimeFormat("zh-CN", {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        timeZone: "Asia/Shanghai",
      })
        .format(new Date(time))
        .replaceAll("/", "-")
    : "未知";
};

function Tag({
  tone,
  children,
}: {
  tone?: "red" | "amber" | "blue" | "green";
  children: React.ReactNode;
}) {
  return (
    <span className="v12-tag" data-tone={tone}>
      <i aria-hidden="true" />
      {children}
    </span>
  );
}

const countCards = [
  { key: "activeFinding", label: "当前告警", caption: "需要关注的触发中记录", to: "/events/alerts" },
  { key: "openIncident", label: "待处理故障", caption: "未恢复、未关闭的故障", to: "/events/incidents" },
  { key: "resource", label: "授权可见资源", caption: "当前集群内可访问的资源", to: "/resources" },
  { key: "runningInvestigation", label: "我的进行中调查", caption: "仅当前身份发起的调查", to: "/events/incidents" },
] as const;

export function OverviewPage() {
  const navigate = useNavigate();
  const { clusterUid: cluster, invalid, candidates, scopeKey } =
    useOperationalCluster();
  const clusterName =
    candidates?.find((c) => c.clusterUid === cluster)?.displayName || cluster;
  const [summaryOpen, setSummaryOpen] = useState(false);
  const [alert, setAlert] = useState<Record<string, unknown>>();
  const [tab, setTab] = useState<"summary" | "timeline" | "raw">("summary");
  const [linkTarget, setLinkTarget] = useState<{
    findingId: string;
    incidentId: string;
  } | null>(null);
  const q = useQuery({
    queryKey: ["overview", cluster],
    enabled: !!cluster,
    queryFn: ({ signal }) =>
      checked(getOverview({ clusterUid: cluster }, requestOptions(signal))),
  });
  const d = record(record(q.data).data);
  const counts = record(d.counts);
  const observedAt = text(d.observedAt) || undefined;
  const findings = useQuery({
    queryKey: ["overview-findings", cluster],
    enabled: !!cluster,
    queryFn: ({ signal }) =>
      checked(
        getFindings({ clusterUid: cluster, limit: 50 }, requestOptions(signal)),
      ),
  });
  const findingRows = list(record(record(findings.data).data).data).map(
    record,
  );
  const firingRows = findingRows.filter(
    (row) => text(row.lifecycleState ?? row.state) === "firing",
  );
  const priorityIncidents = list(d.priorityIncidents).map(record);
  const title = (row: Record<string, unknown>) =>
    [text(row.resourceName), text(row.normalizedSymptom ?? row.title)]
      .filter(Boolean)
      .join(" ") || "（无标题）";
  return (
    <div className="v12-overview-page">
      <PageHeading
        kicker={"工作空间 / " + clusterName}
        title="运行总览"
        description="聚焦当前异常，沿着资源与证据推进处理。"
        extra={<Button onClick={() => { void q.refetch(); void findings.refetch(); }}>刷新快照</Button>}
      />
      <div className="v12-overview-tools">
        <Button onClick={() => setSummaryOpen(true)}>
          授权集群汇总
        </Button>
      </div>
      <div className="v12-catalog-scope">
        <span>
          <i aria-hidden="true" />
          {clusterName}
        </span>
        <code>{cluster}</code>
        <span> / </span>
        <span>Asia/Shanghai · UTC+08:00</span>
        <span className="v12-scope-grow" />
        {observedAt ? <span>快照 {displayTime(observedAt)}</span> : null}
      </div>
      <QueryState
        loading={q.isPending && !!cluster}
        error={q.error}
        noScope={!cluster || invalid}
        retry={() => void q.refetch()}
      >
        <EnvelopeMeta value={d.resourceObservation} />
        {d.resourceError !== null && d.resourceError !== undefined && (
          <Alert
            showIcon
            type="warning"
            title="资源观测暂不可用，资源和健康统计未知"
            description="告警和故障记录仍可查看。请刷新观测或检查能力与来源，不要把未知计数当作零。"
          />
        )}
        <section className="v12-overview-metrics">
          {countCards.map((card) => {
            const value = counts[card.key];
            return (
              <div className="v12-overview-metric" key={card.key}>
                <span className="v12-overview-iconbox" aria-hidden="true">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.55" strokeLinecap="round" strokeLinejoin="round">
                    {card.key === "activeFinding" ? <path d="m12 3 10 18H2zM12 9v5M12 17h.01" /> : null}
                    {card.key === "openIncident" ? (<><rect x="3" y="7" width="18" height="14" rx="2" /><path d="M8 7V3h8v4M3 12h18M10 12v3h4v-3" /></>) : null}
                    {card.key === "resource" ? <path d="m12 3 9 5-9 5-9-5zM3 12l9 5 9-5M3 16l9 5 9-5" /> : null}
                    {card.key === "runningInvestigation" ? <path d="m12 3 2.6 6.4L21 12l-6.4 2.6L12 21l-2.6-6.4L3 12l6.4-2.6z" /> : null}
                  </svg>
                </span>
                <div className="v12-overview-label">{card.label}</div>
                <div className="v12-overview-number">
                  {value === null || value === undefined ? "未知" : text(value)}
                </div>
                <div className="v12-overview-caption">{card.caption}</div>
                <div className="v12-overview-more">
                  <Link to={card.to + "?clusterUid=" + encodeURIComponent(cluster)}>
                    <button className="link">查看明细 →</button>
                  </Link>
                </div>
              </div>
            );
          })}
        </section>
        <section className="v12-overview-card">
          <header className="v12-overview-card-head">
            <h2>优先处理的故障</h2>
            <div className="v12-overview-card-extra">
              <Link to={"/events/incidents?clusterUid=" + encodeURIComponent(cluster)}>
                <button className="link">全部故障 →</button>
              </Link>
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
              {priorityIncidents.map((incident) => {
                const id = text(incident.incidentId);
                const href = "/events/incidents/" + encodeURIComponent(id);
                return (
                  <tr key={id}>
                    <td>
                      <strong>
                        <Link to={href}>
                          <button className="link">{text(incident.title) || id}</button>
                        </Link>
                      </strong>
                      <div className="v12-overview-meta">
                        {[id, text(incident.resourceName)].filter(Boolean).join(" · ")}
                      </div>
                    </td>
                    <td>
                      <Tag tone={text(incident.severity) === "critical" ? "red" : "amber"}>
                        {severityLabel[text(incident.severity)] ?? text(incident.severity)}
                      </Tag>
                    </td>
                    <td>
                      <Tag tone={text(incident.state) === "acknowledged" ? "blue" : undefined}>
                        {incidentStateLabel[text(incident.state)] ?? text(incident.state)}
                      </Tag>
                    </td>
                    <td>
                      <Tag tone={text(incident.rcaStatus) === "probable" ? "amber" : undefined}>
                        {rcaLabel[text(incident.rcaStatus)] ?? text(incident.rcaStatus)}
                      </Tag>
                    </td>
                    <td>
                      {hhmmss(text(incident.startedAt))}
                      <div className="v12-overview-meta">{day(text(incident.startedAt))}</div>
                    </td>
                    <td>
                      <Link to={href}>
                        <button className="link">进入处理 →</button>
                      </Link>
                    </td>
                  </tr>
                );
              })}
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
                <Link to={"/events/alerts?clusterUid=" + encodeURIComponent(cluster)}>
                  <button className="link">进入告警列表 →</button>
                </Link>
              </div>
            </header>
            <QueryState
              loading={findings.isPending}
              error={findings.error}
              retry={() => void findings.refetch()}
            >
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
                  {firingRows.map((row) => {
                    const findingId = text(row.findingId);
                    return (
                      <tr key={findingId}>
                        <td>
                          <strong>{title(row)}</strong>
                          <div className="v12-overview-meta">{findingId.slice(0, 8)}</div>
                        </td>
                        <td>
                          <Link to={"/resources/detail?clusterUid=" + encodeURIComponent(cluster) + "&canonicalId=" + encodeURIComponent(text(row.resourceCanonicalId))}>
                            <button className="link">{text(row.resourceName) || text(row.resourceCanonicalId)}</button>
                          </Link>
                          <div className="v12-overview-meta">{text(row.namespace)}</div>
                        </td>
                        <td>
                          <Tag tone={text(row.severity) === "critical" ? "red" : "amber"}>
                            {severityLabel[text(row.severity)] ?? text(row.severity)}
                          </Tag>
                        </td>
                        <td>
                          <Tag tone={text(row.lifecycleState ?? row.state) === "firing" ? "red" : "green"}>
                            {findingStateLabel[text(row.lifecycleState ?? row.state)] ?? text(row.lifecycleState ?? row.state)}
                          </Tag>
                        </td>
                        <td>
                          {hhmmss(text(row.startsAt))}
                          <div className="v12-overview-meta">
                            {row.resolvedAt ? day(text(row.resolvedAt)) : "尚未恢复"}
                          </div>
                        </td>
                        <td>{sourceLabels[text(row.sourceRegistrationId)] ?? text(row.sourceRegistrationId)}</td>
                        <td>
                          <div className="v12-overview-row-actions">
                            <button
                              className="v12-overview-quiet"
                              onClick={() => {
                                setAlert(row);
                                setTab("summary");
                              }}
                            >
                              详情
                            </button>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </QueryState>
          </section>
        </div>
      </QueryState>
      <V12Drawer
        open={summaryOpen}
        title="授权集群汇总"
        onClose={() => setSummaryOpen(false)}
        width={540}
        rootClassName="v12-overview-layer"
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
              {(candidates ?? []).map((entry) => (
                <SummaryRow key={entry.clusterUid} clusterUid={entry.clusterUid} name={entry.displayName} navigate={navigate} />
              ))}
            </tbody>
          </table>
          <Note>汇总仅包含当前身份授权范围，不提供跨集群批量命令。</Note>
        </div>
      </V12Drawer>
      <V12Drawer
        open={!!alert}
        title={alert ? title(alert) : ""}
        onClose={() => setAlert(undefined)}
        width={540}
        rootClassName="v12-overview-layer"
        footer={
          alert ? (
            <Space wrap>
              <Button type="primary" onClick={() => navigate("/events/incidents/" + encodeURIComponent(text(alert.incidentId)) + "?clusterUid=" + encodeURIComponent(cluster))}>
                进入关联故障
              </Button>
              <Button onClick={() => navigate("/resources/detail?clusterUid=" + encodeURIComponent(cluster) + "&canonicalId=" + encodeURIComponent(text(alert.resourceCanonicalId)))}>
                资源详情
              </Button>
              <Button
                onClick={() => {
                  setLinkTarget({
                    findingId: text(alert.findingId),
                    incidentId: text(alert.incidentId),
                  });
                  setAlert(undefined);
                }}
              >
                关联 / 纠正故障
              </Button>
            </Space>
          ) : null
        }
      >
        {alert ? (
          <div>
            <div className="v12-overview-tabbar" role="tablist">
              {(
                [
                  ["summary", "告警概况"],
                  ["timeline", "状态时间线"],
                  ["raw", "原始数据"],
                ] as const
              ).map(([key, labelText]) => (
                <button
                  key={key}
                  role="tab"
                  aria-selected={tab === key}
                  className={tab === key ? "active" : ""}
                  onClick={() => setTab(key)}
                >
                  {labelText}
                </button>
              ))}
            </div>
            {tab === "summary" ? (
              <dl className="v12-key-values">
                <div><dt>编号</dt><dd>{text(alert.findingId).slice(0, 8)}</dd></div>
                <div><dt>严重度</dt><dd><Tag tone={text(alert.severity) === "critical" ? "red" : "amber"}>{severityLabel[text(alert.severity)] ?? text(alert.severity)}</Tag></dd></div>
                <div><dt>当前状态</dt><dd><Tag tone={text(alert.lifecycleState ?? alert.state) === "firing" ? "red" : "green"}>{findingStateLabel[text(alert.lifecycleState ?? alert.state)] ?? text(alert.lifecycleState ?? alert.state)}</Tag></dd></div>
                <div><dt>主资源</dt><dd>{text(alert.resourceName) || text(alert.resourceCanonicalId)}</dd></div>
                <div><dt>所属集群</dt><dd>{clusterName}</dd></div>
                <div><dt>命名空间</dt><dd>{text(alert.namespace)}</dd></div>
                <div><dt>数据来源</dt><dd>{sourceLabels[text(alert.sourceRegistrationId)] ?? text(alert.sourceRegistrationId)}</dd></div>
                <div><dt>首次发现</dt><dd>{displayTime(alert.startsAt)}</dd></div>
                <div><dt>最近观测</dt><dd>{displayTime(alert.observedAt)}</dd></div>
                <div><dt>恢复时间</dt><dd>{alert.resolvedAt ? displayTime(alert.resolvedAt) : "尚未恢复"}</dd></div>
                {text(alert.incidentId) ? (
                  <div><dt>关联故障</dt><dd>{text(alert.incidentId)}</dd></div>
                ) : null}
              </dl>
            ) : null}
            {tab === "timeline" ? (
              <div className="v12-overview-timeline">
                <div className="v12-overview-time-item">
                  <time>{hhmmss(text(alert.startsAt))}</time>
                  <h3>来源首次报告异常</h3>
                  <p>{sourceLabels[text(alert.sourceRegistrationId)] ?? text(alert.sourceRegistrationId)}</p>
                </div>
                {alert.resolvedAt ? (
                  <div className="v12-overview-time-item">
                    <time>{hhmmss(text(alert.resolvedAt))}</time>
                    <h3>来源确认恢复</h3>
                    <p>{sourceLabels[text(alert.sourceRegistrationId)] ?? text(alert.sourceRegistrationId)}</p>
                  </div>
                ) : null}
              </div>
            ) : null}
            {tab === "raw" ? (
              <pre className="v12-overview-code">{JSON.stringify(alert, null, 2)}</pre>
            ) : null}
          </div>
        ) : null}
      </V12Drawer>
      <AlertLinkDialog
        open={!!linkTarget}
        findingId={linkTarget?.findingId ?? ""}
        currentIncidentId={linkTarget?.incidentId ?? ""}
        clusterUid={cluster}
        onClose={() => setLinkTarget(null)}
      />
    </div>
  );
}

function SummaryRow({
  clusterUid,
  name,
  navigate,
}: {
  clusterUid: string;
  name: string;
  navigate: (path: string) => void;
}) {
  const summary = useQuery({
    queryKey: ["overview", clusterUid],
    enabled: !!clusterUid,
    queryFn: ({ signal }) =>
      checked(getOverview({ clusterUid }, requestOptions(signal))),
  });
  const counts = record(record(record(summary.data).data).data).counts;
  const value = (key: string) => {
    const v = record(counts)[key];
    return v === null || v === undefined ? "未知" : text(v);
  };
  return (
    <tr>
      <td>{name}</td>
      <td>{value("resource")}</td>
      <td>{value("activeFinding")}</td>
      <td>{value("openIncident")}</td>
      <td>
        <button className="link" onClick={() => navigate("/overview?clusterUid=" + encodeURIComponent(clusterUid))}>
          进入集群
        </button>
      </td>
    </tr>
  );
}
