import { IncidentRecord } from "../components/IncidentRecord";
import { RegionBoundary } from "../components/RegionBoundary";
import { lazy, Suspense, useState, useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { IncidentStateActions } from "../components/IncidentStateActions";
import { Tabs, Button, Space, Table, Select } from "antd";
import { Link, useParams, useSearchParams } from "react-router-dom";
import {
  getIncident,
  getIncidentTimeline,
  getFindings,
  getIncidentRCA,
  getResourceByCanonicalID,
  getAssistantCapabilities,
} from "../api/generated/platform";
import type {
  IncidentSuccessV2,
  CurrentRCASuccessV2,
} from "../api/generated/models";
import { checked, requestOptions } from "../api/client";
import { PageHeader } from "../components/v12/primitives";
import { useOperationalCluster } from "../app/ClusterContext";
import { IncidentContext } from "../features/events/IncidentContext";
import { FindingDrawer } from "../features/events/FindingDrawer";
import { AlertLinkDialog } from "../features/collab/AlertLinkDialog";
import {
  EventTag,
  eventTime,
  eventDate,
} from "../features/events/presentation";
import "../features/events/events.css";
import "../features/events/incidents.css";
import "../features/events/incident-regions.css";
import "../features/events/incident-action.css";
import { QueryState } from "../components/QueryState";
import { Details } from "../components/Details";
import { Status } from "../components/Status";
import { record, list, text } from "../components/data";
const GraphView = lazy(() =>
  import("../features/graph/GraphView").then((m) => ({ default: m.GraphView })),
);
const ResourceGraphExplorer = lazy(() =>
  import("../features/graph/ResourceGraphExplorer").then((m) => ({
    default: m.ResourceGraphExplorer,
  })),
);
const RCAPanel = lazy(() =>
  import("../features/rca/RCAPanel").then((m) => ({ default: m.RCAPanel })),
);
const EvidencePanel = lazy(() =>
  import("../features/evidence/EvidencePanel").then((m) => ({
    default: m.EvidencePanel,
  })),
);
const InvestigationPanel = lazy(() =>
  import("../features/investigation/InvestigationPanel").then((m) => ({
    default: m.InvestigationPanel,
  })),
);
const CommandComposer = lazy(() =>
  import("../features/action/CommandComposer").then((m) => ({
    default: m.CommandComposer,
  })),
);
const AuditPage = lazy(() =>
  import("./admin/AuditPage").then((m) => ({ default: m.AuditPage })),
);
import { useAuth } from "../auth/AuthProvider";
import { IncidentCollaboration } from "../features/collab/IncidentCollaboration";
import { AskAssistantEntry } from "../features/assistant/AskAssistantEntry";
import { IncidentCaseDrafts } from "../features/investigation/IncidentCaseDrafts";
export function IncidentWorkspace() {
  const { incidentId = "" } = useParams();
  const client = useQueryClient();
  const [url, setUrl] = useSearchParams();
  const tab = url.get("tab") || "overview";
  const auth = useAuth();
  const { scopeKey, candidates } = useOperationalCluster();
  const identity = `${scopeKey}:${auth.session?.subject}:${incidentId}`;
  const [selectedFinding, setSelectedFinding] = useState<string>();
  const [association, setAssociation] = useState<{
    findingId: string;
    incidentId: string;
  }>();
  useEffect(() => {
    setSelectedFinding(undefined);
    setAssociation(undefined);
  }, [identity]);
  const investigationTabs = [
    ["findings", "故障告警"],
    ["evidence", "故障证据"],
    ["rca", "根本原因分析"],
    ["graph", "关联关系"],
    ["investigation", "调查记录"],
    ["resources", "影响资源"],
  ];
  const primary = investigationTabs.some(([value]) => value === tab)
    ? "investigation"
    : tab === "audit"
      ? "timeline"
      : tab;
  const chooseTab = (value: string) => {
    const n = new URLSearchParams(url);
    n.set("tab", value);
    n.delete("cursor");
    setUrl(n);
  };
  const q = useQuery({
    queryKey: ["incident", incidentId, identity],
    queryFn: async ({ signal }) =>
      checked(getIncident(incidentId, requestOptions(signal))),
  });
  const incident = (q.data as IncidentSuccessV2 | undefined)?.data;
  const graphSource =
    url.get("graphSource") === "current" ||
    (!url.has("graphSource") && !incident?.currentRcaRevision)
      ? "current"
      : "snapshot";
  const summaryFindings = useQuery({
    queryKey: ["incident-summary-findings", incidentId, identity],
    enabled: !!incident && !q.isError,
    queryFn: ({ signal }) =>
      checked(
        getFindings(
          { incidentId, clusterUid: incident!.clusterUid, limit: 50 },
          requestOptions(signal),
        ),
      ),
  });
  const resource = useQuery({
    queryKey: [
      "incident-resource",
      incidentId,
      identity,
      incident?.resourceCanonicalId,
    ],
    enabled: !!incident && !q.isError,
    queryFn: ({ signal }) =>
      checked(
        getResourceByCanonicalID(
          { canonicalId: incident!.resourceCanonicalId },
          requestOptions(signal),
        ),
      ),
  });
  const preview = useQuery({
    queryKey: ["incident-overview-timeline", incidentId, identity],
    enabled: !!incident && !q.isError && tab === "overview",
    queryFn: ({ signal }) =>
      checked(
        getIncidentTimeline(incidentId, { limit: 10 }, requestOptions(signal)),
      ),
  });
  const findings =
    summaryFindings.isError || summaryFindings.isFetching
      ? []
      : list(record(summaryFindings.data).data).map(record);
  const node =
    resource.isError || resource.isFetching
      ? undefined
      : list(record(record(resource.data).data).nodes)
          .map(record)
          .find((n) => n.canonicalId === incident?.resourceCanonicalId);
  const name =
    typeof node?.name === "string" && node.name
      ? node.name
      : incident?.resourceCanonicalId || "正在读取资源";
  const title =
    typeof findings[0]?.normalizedSymptom === "string" &&
    findings[0].normalizedSymptom
      ? findings[0].normalizedSymptom
      : name;
  const severity =
    ["critical", "warning", "info"].find((value) =>
      findings.some((f) => f.severity === value),
    ) || "unknown";
  const clusterName =
    candidates?.find((c) => c.clusterUid === incident?.clusterUid)
      ?.displayName ||
    incident?.clusterUid ||
    "";
  const assistantHref = `/assistant?${new URLSearchParams({ incidentId, clusterUid: incident?.clusterUid || "" })}`;
  const assistant = useQuery({
    queryKey: ["incident-assistant-capabilities", incident?.clusterUid],
    enabled: tab === "investigation" && !!incident?.clusterUid,
    queryFn: ({ signal }) =>
      checked(
        getAssistantCapabilities(
          { clusterUid: incident!.clusterUid },
          requestOptions(signal),
        ),
      ),
  });
  const assistantAvailable =
    !!assistant.data?.data.enabled &&
    assistant.data.data.taskKinds.includes("incident_followup");
  const rca = useQuery({
    queryKey: ["rca", incidentId],
    enabled:
      !!incident &&
      incident.currentRcaRevision > 0 &&
      ["overview", "graph"].includes(tab),
    queryFn: async ({ signal }) =>
      checked(getIncidentRCA(incidentId, requestOptions(signal))),
  });
  const content = useQuery({
    queryKey: ["incident-region", incidentId, tab, url.get("cursor")],
    enabled: !!incident && ["timeline", "findings", "resources"].includes(tab),
    queryFn: async ({ signal }) =>
      tab === "timeline"
        ? checked(
            getIncidentTimeline(
              incidentId,
              { limit: 50, cursor: url.get("cursor") || undefined },
              requestOptions(signal),
            ),
          )
        : tab === "findings"
          ? checked(
              getFindings(
                {
                  clusterUid: incident!.clusterUid,
                  incidentId,
                  limit: 50,
                  cursor: url.get("cursor") || undefined,
                },
                requestOptions(signal),
              ),
            )
          : checked(
              getResourceByCanonicalID(
                { canonicalId: incident!.resourceCanonicalId },
                requestOptions(signal),
              ),
            ),
  });
  const evidence = (id: string) => {
    const n = new URLSearchParams(url);
    n.set("tab", "evidence");
    n.set("evidenceId", id);
    setUrl(n);
  };
  const region = (
    <QueryState
      loading={content.isPending}
      error={content.error}
      retry={() => void content.refetch()}
    >
      {tab === "resources" ? (
        <Space orientation="vertical" className="full-width">
          <Space wrap>
            <Status value={record(record(content.data).data).freshness} />
            <Link
              to={
                "/resources/detail?canonicalId=" +
                encodeURIComponent(incident?.resourceCanonicalId ?? "")
              }
            >
              查看资源详情与关系
            </Link>
          </Space>
          {list(record(record(content.data).data).nodes).map((node, index) => {
            const value = record(node).canonicalId;
            const canonicalId =
              typeof value === "string" && value ? value : undefined;
            return (
              <Space
                key={text(record(node).canonicalId ?? index)}
                orientation="vertical"
                style={{ width: "100%" }}
              >
                <AskAssistantEntry
                  entry={{
                    clusterUid: incident?.clusterUid || "",
                    canonicalId,
                    mode: "troubleshoot",
                  }}
                  label="发起排查"
                  disabled={!canonicalId}
                  reason="该节点没有可用的资源身份，不能发起排查。"
                />
                <Details value={node} />
              </Space>
            );
          })}
        </Space>
      ) : tab === "timeline" ? (
        <section className="v12-event-card">
          <header className="v12-evidence-head">
            <h2>时间线与记录</h2>
            <div className="v12-actions">
              {auth.session?.roles.includes("platform_admin") && (
                <Button onClick={() => chooseTab("audit")}>操作审计</Button>
              )}
              <Button onClick={() => void content.refetch()}>刷新记录</Button>
            </div>
          </header>
          <div className="v12-evidence-records">
            <div className="v12-incident-timeline">
              {list(record(content.data).data).map((value, index) => (
                <IncidentRecord
                  key={text(record(value).timelineId ?? index)}
                  value={value}
                  kind="timeline"
                  onEvidence={evidence}
                />
              ))}
            </div>
            {!list(record(content.data).data).length && (
              <p>当前没有可见的处理记录。</p>
            )}
          </div>
          <div className="pagination">
            <span>{`本页 ${list(record(content.data).data).length} 条 · 每页最多 50 条`}</span>
            <Button
              disabled={!record(record(content.data).meta).nextCursor}
              onClick={() => {
                const next = new URLSearchParams(url);
                next.set(
                  "cursor",
                  text(record(record(content.data).meta).nextCursor),
                );
                setUrl(next);
              }}
            >
              下一页
            </Button>
          </div>
        </section>
      ) : Array.isArray(record(content.data).data) ? (
        <>
          <Table
            rowKey={(r, i) =>
              text(record(r).timelineId ?? record(r).findingId ?? i)
            }
            dataSource={list(record(content.data).data)}
            pagination={false}
            scroll={{ x: 600 }}
            columns={[
              {
                title: tab === "findings" ? "异常现象与关联证据" : "处理事件",
                render: (_, r) => (
                  <IncidentRecord
                    value={r}
                    kind={tab === "findings" ? "finding" : "timeline"}
                    onEvidence={evidence}
                  />
                ),
              },
            ]}
          />
          <Button
            disabled={!record(record(content.data).meta).nextCursor}
            onClick={() => {
              const n = new URLSearchParams(url);
              n.set(
                "cursor",
                text(record(record(content.data).meta).nextCursor),
              );
              setUrl(n);
            }}
          >
            下一页
          </Button>
        </>
      ) : (
        <Details value={record(content.data).data} />
      )}
    </QueryState>
  );
  const rcaStatus = !incident?.currentRcaRevision
    ? "unresolved"
    : !rca.isError && !rca.isFetching
      ? text(
          record(record(record(record(rca.data).data).revision).result).status,
        )
      : "unverified";
  const stateIndex = ["resolved", "closed"].includes(incident?.state || "")
    ? 3
    : incident?.state === "mitigating"
      ? 2
      : incident?.state === "investigating"
        ? 1
        : 0;
  return (
    <div className="v12-incident-page">
      <QueryState
        loading={q.isPending}
        error={q.error}
        retry={() => void q.refetch()}
      >
        {incident && (
          <>
            <PageHeader
              kicker={`${incidentId} / 故障工作区`}
              title={title}
              description={`主资源 ${name} · ${incident.namespace || "集群级资源"}`}
              actions={
                <>
                  <Link to="/events/incidents">
                    <Button>返回故障列表</Button>
                  </Link>
                  <div className="v12-incident-actions">
                    <IncidentCaseDrafts
                      incidentId={incidentId}
                      revision={incident.revision}
                      state={incident.state}
                      canonicalId={incident.resourceCanonicalId}
                    />
                    <IncidentStateActions
                      key={incidentId}
                      incidentId={incidentId}
                      state={text(incident.state)}
                      revision={Number(incident.revision)}
                      onChanged={async () => {
                        await Promise.all([
                          client.invalidateQueries({
                            queryKey: ["incident", incidentId],
                          }),
                          client.invalidateQueries({
                            queryKey: ["incident-region", incidentId],
                          }),
                          client.invalidateQueries({ queryKey: ["incidents"] }),
                        ]);
                      }}
                    />
                  </div>
                </>
              }
            />
            <QueryState
              loading={summaryFindings.isPending || resource.isPending}
              error={summaryFindings.error || resource.error}
              retry={() => {
                void summaryFindings.refetch();
                void resource.refetch();
              }}
            />
            <div className="v12-incident-meta">
              <EventTag value={severity} />
              <EventTag value={incident.state} />
              <EventTag
                value={rcaStatus === "未提供" ? "unverified" : rcaStatus}
              />
              <span className="muted">{`登记于 ${eventDate(incident.createdAt)} ${eventTime(incident.createdAt)}`}</span>
              <span className="grow" />
              <span className="muted">{`记录版本 r${incident.revision}`}</span>
            </div>
            <div className="v12-incident-steps">
              {["发现异常", "调查分析", "人工处置", "恢复验证"].map(
                (value, index) => (
                  <div
                    key={value}
                    className={`v12-incident-step${index === stateIndex ? " active" : ""}`}
                  >
                    <b>{index + 1}</b>
                    {value}
                  </div>
                ),
              )}
            </div>
            <div
              className="v12-incident-tabs"
              role="tablist"
              aria-label="故障工作区"
            >
              {[
                ["overview", "故障概况"],
                ["investigation", "调查与证据"],
                ["action", "人工处置与验证"],
                ["timeline", "时间线与记录"],
              ].map(([key, label]) => (
                <button
                  key={key}
                  role="tab"
                  aria-selected={primary === key}
                  onClick={() =>
                    chooseTab(key === "investigation" ? "evidence" : key)
                  }
                >
                  {label}
                </button>
              ))}
            </div>
            <IncidentCollaboration
              key={"collab-" + identity + "-" + incident.revision}
              showRecords={primary === "timeline"}
              incidentId={incidentId}
              state={text(incident.state)}
              revision={Number(incident.revision)}
              assigneeSubject={incident.assigneeSubject ?? ""}
              currentSubject={auth.session?.subject ?? ""}
              isAdmin={!!auth.session?.roles.includes("platform_admin")}
              onChanged={async () => {
                await Promise.all([
                  client.invalidateQueries({
                    queryKey: ["incident", incidentId],
                  }),
                  client.invalidateQueries({
                    queryKey: ["incident-region", incidentId],
                  }),
                  client.invalidateQueries({ queryKey: ["incidents"] }),
                ]);
              }}
            />
            {primary === "investigation" && (
              <div
                className="v12-incident-tabs"
                role="tablist"
                aria-label="调查与证据"
              >
                {investigationTabs.map(([key, label]) => (
                  <button
                    key={key}
                    role="tab"
                    aria-selected={tab === key}
                    onClick={() => chooseTab(key)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            )}
            {tab === "audit" &&
              auth.session?.roles.includes("platform_admin") && (
                <div className="v12-actions">
                  <Button
                    onClick={() =>
                      chooseTab(tab === "audit" ? "timeline" : "audit")
                    }
                  >
                    {tab === "audit" ? "返回时间线" : "操作审计"}
                  </Button>
                </div>
              )}
            <section className="v12-incident-region">
              <Suspense fallback={<div role="status">正在加载工作台区域…</div>}>
                <Tabs
                  className="v12-incident-content-tabs"
                  activeKey={tab}
                  destroyOnHidden
                  onChange={(v) => {
                    const n = new URLSearchParams(url);
                    n.set("tab", v);
                    n.delete("cursor");
                    setUrl(n);
                  }}
                  items={[
                    {
                      key: "overview",
                      label: "故障概况",
                      children: (
                        <div className="v12-incident-main">
                          <div>
                            <section className="v12-event-card">
                              <header className="v12-event-card-head">
                                <h2>故障摘要</h2>
                              </header>
                              <div className="v12-incident-body">
                                <h3>{title}</h3>
                                <p>
                                  关联告警和分析版本分别保留。缺少证据时不能仅凭故障记录确认原因。
                                </p>
                                <QueryState
                                  loading={summaryFindings.isPending}
                                  error={summaryFindings.error}
                                  retry={() => void summaryFindings.refetch()}
                                >
                                  <div style={{ overflowX: "auto" }}>
                                    <table className="v12-event-table">
                                      <thead>
                                        <tr>
                                          {[
                                            "关联告警",
                                            "严重度",
                                            "状态",
                                            "查看",
                                          ].map((label) => (
                                            <th key={label}>{label}</th>
                                          ))}
                                        </tr>
                                      </thead>
                                      <tbody>
                                        {findings.map((f) => (
                                          <tr key={text(f.findingId)}>
                                            <td>{text(f.normalizedSymptom)}</td>
                                            <td>
                                              <EventTag
                                                value={text(f.severity)}
                                              />
                                            </td>
                                            <td>
                                              <EventTag
                                                value={text(f.lifecycleState)}
                                              />
                                            </td>
                                            <td>
                                              <button
                                                className="v12-event-link"
                                                onClick={() =>
                                                  setSelectedFinding(
                                                    text(f.findingId),
                                                  )
                                                }
                                              >
                                                告警详情
                                              </button>
                                            </td>
                                          </tr>
                                        ))}
                                      </tbody>
                                    </table>
                                  </div>
                                  {!findings.length && (
                                    <p>当前没有可见的关联告警。</p>
                                  )}
                                  <div className="v12-event-meta">
                                    {`本页 ${findings.length} 条${record(record(summaryFindings.data).meta).nextCursor ? " · 尚有后续记录" : ""}`}
                                    <Button
                                      type="link"
                                      onClick={() => chooseTab("findings")}
                                    >
                                      查看告警记录
                                    </Button>
                                  </div>
                                </QueryState>
                              </div>
                            </section>
                            <section className="v12-event-card">
                              <header className="v12-event-card-head">
                                <h2>处理进展</h2>
                                <Button
                                  type="link"
                                  onClick={() => chooseTab("timeline")}
                                >
                                  全部记录
                                </Button>
                              </header>
                              <div className="v12-incident-body">
                                <QueryState
                                  loading={preview.isPending}
                                  error={preview.error}
                                  retry={() => void preview.refetch()}
                                >
                                  <div className="v12-incident-timeline">
                                    {!preview.isError &&
                                      list(record(preview.data).data).map(
                                        (value, index) => (
                                          <IncidentRecord
                                            key={text(
                                              record(value).timelineId ?? index,
                                            )}
                                            value={value}
                                            kind="timeline"
                                            onEvidence={evidence}
                                          />
                                        ),
                                      )}
                                  </div>
                                  {!list(record(preview.data).data).length && (
                                    <p>当前没有可见的处理记录。</p>
                                  )}
                                </QueryState>
                              </div>
                            </section>
                          </div>
                          <IncidentContext
                            incident={incident}
                            clusterName={clusterName}
                            resourceName={name}
                            findingCount={findings.length}
                            assistantHref={assistantHref}
                            onGraph={() => chooseTab("graph")}
                          />
                        </div>
                      ),
                    },
                    { key: "timeline", label: "处理时间线", children: region },
                    { key: "findings", label: "故障告警", children: region },
                    { key: "resources", label: "影响资源", children: region },
                    {
                      key: "graph",
                      label: "诊断关系图",
                      children: (
                        <section className="v12-event-card">
                          <header className="v12-evidence-head">
                            <h2>关联关系</h2>
                          </header>
                          <div className="v12-incident-body">
                            <Select
                              aria-label="图谱数据来源"
                              value={graphSource}
                              onChange={(v) => {
                                const n = new URLSearchParams(url);
                                n.set("graphSource", v);
                                setUrl(n);
                              }}
                              options={[
                                {
                                  value: "snapshot",
                                  label: "此次 RCA 的冻结诊断快照",
                                },
                                {
                                  value: "current",
                                  label: "当前资源关系（独立查询）",
                                },
                              ]}
                            />
                            {graphSource === "current" ? (
                              <>
                                <p className="status-note">
                                  当前查询不修改冻结 RCA
                                  快照，也不表示原诊断已更新。
                                </p>
                                <ResourceGraphExplorer
                                  incidentId={incidentId}
                                  key={
                                    url.get("graphRoot") ||
                                    incident.resourceCanonicalId
                                  }
                                  canonicalId={
                                    url.get("graphRoot") ||
                                    incident.resourceCanonicalId
                                  }
                                />
                              </>
                            ) : (
                              <QueryState
                                loading={
                                  incident.currentRcaRevision > 0 &&
                                  rca.isPending
                                }
                                error={rca.error}
                                retry={() => void rca.refetch()}
                              >
                                <p className="status-note">
                                  此图展示该次根因分析记录的资源关系。请核对观测版本和新鲜度，历史关系可能已经变化。
                                </p>
                                <GraphView
                                  incidentId={incidentId}
                                  rootCanonicalId={incident.resourceCanonicalId}
                                  expandLabel="查看该节点的当前关系"
                                  onExpand={(id) => {
                                    const n = new URLSearchParams(url);
                                    n.set("graphRoot", id);
                                    n.set("graphSource", "current");
                                    setUrl(n);
                                  }}
                                  scopeKey={"incident:" + incidentId}
                                  value={
                                    (
                                      rca.data as
                                        | CurrentRCASuccessV2
                                        | undefined
                                    )?.data.revision.inputManifest.graph
                                  }
                                />
                              </QueryState>
                            )}
                          </div>
                        </section>
                      ),
                    },
                    {
                      key: "evidence",
                      label: "故障证据",
                      children: <EvidencePanel incidentId={incidentId} />,
                    },
                    {
                      key: "rca",
                      label: "根因分析",
                      children: (
                        <RCAPanel
                          incidentId={incidentId}
                          onEvidence={evidence}
                        />
                      ),
                    },
                    {
                      key: "investigation",
                      label: "智能调查",
                      children: (
                        <>
                          <QueryState
                            loading={assistant.isPending}
                            error={assistant.error}
                            retry={() => void assistant.refetch()}
                          />
                          <InvestigationPanel
                            scopeKey={identity}
                            incident={incident}
                            onEvidence={evidence}
                            assistantHref={
                              assistantAvailable ? assistantHref : undefined
                            }
                            creationBlocked={
                              assistant.isPending ||
                              assistant.isError ||
                              !assistantAvailable
                            }
                          />
                        </>
                      ),
                    },
                    {
                      key: "action",
                      label: "人工处置",
                      children: auth.session?.roles.includes("operator") ? (
                        <div className="v12-incident-main">
                          <section className="v12-event-card">
                            <header className="v12-evidence-head">
                              <h2>输入实际命令</h2>
                            </header>
                            <div className="v12-incident-body">
                              <CommandComposer incident={incident} />
                            </div>
                          </section>
                          <IncidentContext
                            incident={incident}
                            clusterName={clusterName}
                            resourceName={name}
                            findingCount={findings.length}
                            assistantHref={assistantHref}
                            onGraph={() => chooseTab("graph")}
                          />
                        </div>
                      ) : (
                        <p>
                          人工命令需要运维操作员授权。管理权限不赋予执行权限。
                        </p>
                      ),
                    },
                    {
                      key: "audit",
                      label: "操作审计",
                      children: auth.session?.roles.includes(
                        "platform_admin",
                      ) ? (
                        <AuditPage
                          incidentId={incidentId}
                          scopeKey={identity}
                          embedded
                        />
                      ) : (
                        <p>
                          审计记录需要平台管理员授权；操作流程仍显示自身执行与后检查结果。
                        </p>
                      ),
                    },
                  ].map((item) => ({
                    ...item,
                    children: (
                      <RegionBoundary key={item.key}>
                        {item.children}
                      </RegionBoundary>
                    ),
                  }))}
                />
              </Suspense>
            </section>
            {selectedFinding && (
              <FindingDrawer
                key={identity + selectedFinding}
                findingId={selectedFinding}
                clusterName={clusterName}
                resourceName={
                  findings.find((f) => f.findingId === selectedFinding)
                    ?.resourceCanonicalId === incident.resourceCanonicalId
                    ? name
                    : text(
                        findings.find((f) => f.findingId === selectedFinding)
                          ?.resourceCanonicalId,
                      )
                }
                scopeKey={identity}
                onClose={() => setSelectedFinding(undefined)}
                onAssociate={(findingId) =>
                  setAssociation({ findingId, incidentId: incident.incidentId })
                }
              />
            )}
            {association && (
              <AlertLinkDialog
                open
                findingId={association.findingId}
                currentIncidentId={association.incidentId}
                clusterUid={incident.clusterUid}
                onClose={() => setAssociation(undefined)}
              />
            )}
          </>
        )}
      </QueryState>
    </div>
  );
}
