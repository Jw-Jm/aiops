import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Alert, Button } from "antd";
import { Link, useSearchParams } from "react-router-dom";
import { getFindings, getIncidents } from "../api/generated/platform";
import { checked, requestOptions } from "../api/client";
import { useOperationalCluster } from "../app/ClusterContext";
import { useAuth } from "../auth/AuthProvider";
import { PageHeading } from "../components/PageHeading";
import { QueryState } from "../components/QueryState";
import { EnvelopeMeta } from "../components/EnvelopeMeta";
import { useResourceNames, resourceLabel } from "../components/ResourceLabel";
import { list, record, text, publicValue } from "../components/data";
import { AlertLinkDialog } from "../features/collab/AlertLinkDialog";
import { AssistantDrillNotice } from "../features/assistant/drill";
import { FindingDrawer } from "../features/events/FindingDrawer";
import {
  EventTag,
  eventLabels,
  eventTime,
  eventDate,
  eventTitle,
} from "../features/events/presentation";
import "../features/events/events.css";
import { NotificationsPage } from "./admin/NotificationsPage";

export function FindingsPage({ incidents = false }: { incidents?: boolean }) {
  const [url, setUrl] = useSearchParams(),
    auth = useAuth();
  const {
    clusterUid: cluster,
    invalid,
    candidates,
    scopeKey,
  } = useOperationalCluster();
  const management =
    !incidents &&
    ["rules", "silences", "channels"].includes(url.get("section") || "")
      ? (url.get("section") as "rules" | "silences" | "channels")
      : undefined;
  const clusterName =
    candidates?.find((c) => c.clusterUid === cluster)?.displayName || cluster;
  const [selected, setSelected] = useState<string | null>(null),
    [alertLink, setAlertLink] = useState<{
      findingId: string;
      incidentId: string;
    } | null>(null),
    [exporting, setExporting] = useState(false),
    [error, setError] = useState<Error>();
  const operation = useRef<AbortController | null>(null);
  const params = {
    clusterUid: cluster,
    limit: 50,
    ...(!incidents && url.get("state") !== "all"
      ? { state: url.get("state") || "firing" }
      : {}),
    ...Object.fromEntries(
      [
        "assistantQueryResultId",
        "assistantGroup",
        "state",
        "severity",
        "resourceCanonicalId",
        "cursor",
        ...(incidents
          ? ["rcaStatus", "openedFrom", "openedTo"]
          : ["sourceSystem", "observedFrom", "observedTo"]),
      ]
        .filter((k) => url.has(k) && !(k === "state" && url.get(k) === "all"))
        .map((k) => [k, url.get(k)!]),
    ),
  };
  const identity =
    scopeKey +
    "|" +
    JSON.stringify(params) +
    "|" +
    incidents +
    "|" +
    management;
  useEffect(() => {
    setSelected(null);
    setAlertLink(null);
    setError(undefined);
    setExporting(false);
    return () => operation.current?.abort();
  }, [identity]);
  const update = (k: string, v: string) => {
    const n = new URLSearchParams(url);
    n.delete("cursor");
    if (v) n.set(k, v);
    else if (k === "state" && !incidents) n.set(k, "all");
    else n.delete(k);
    setUrl(n);
  };
  const read = async (signal?: AbortSignal) =>
    incidents
      ? checked(getIncidents(params, requestOptions(signal)))
      : checked(getFindings(params, requestOptions(signal)));
  const q = useQuery({
    queryKey: [incidents ? "incidents" : "findings", scopeKey, params],
    enabled: !!cluster && !invalid && !management,
    queryFn: ({ signal }) => read(signal),
  });
  const rows = list(record(q.data).data).map(record),
    meta = record(q.data).meta;
  const names = useResourceNames(
    cluster,
    (management ? [] : rows).map((r) => text(r.resourceCanonicalId)),
  );
  const label = (row: Record<string, unknown>) =>
    resourceLabel(row.resourceCanonicalId, names);
  const filterState = url.get("state") || (!incidents ? "firing" : "");
  const exportPage = async () => {
    if (exporting || q.isError || !rows.length) return;
    const controller = new AbortController();
    operation.current = controller;
    setExporting(true);
    setError(undefined);
    const ids = new Set(rows.map((r) => text(r.findingId)));
    try {
      const fresh = await read(controller.signal);
      if (controller.signal.aborted) return;
      const data = list(record(fresh).data)
        .map(record)
        .filter((r) => ids.has(text(r.findingId)));
      const blob = new Blob(
        [
          JSON.stringify(
            {
              scope: params,
              readAt: new Date().toISOString(),
              data: publicValue(data),
              meta: publicValue(record(fresh).meta),
            },
            null,
            2,
          ),
        ],
        { type: "application/json" },
      );
      const address = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = address;
      a.download = "findings-" + cluster + "-page.json";
      a.click();
      URL.revokeObjectURL(address);
    } catch (e) {
      if (!controller.signal.aborted)
        setError(
          e instanceof Error
            ? e
            : new Error("导出未完成，请重新核对当前告警。"),
        );
    } finally {
      if (!controller.signal.aborted) setExporting(false);
    }
  };
  const field = (
    key: string,
    labelText: string,
    options?: string[],
    dateTime = false,
  ) => {
    const id = "event-filter-" + key,
      value = url.get(key) || (!incidents && key === "state" ? "firing" : "");
    return (
      <div className="v12-event-filter" key={key}>
        <label htmlFor={id}>{labelText}</label>
        {options ? (
          <select
            id={id}
            value={value === "all" ? "" : value}
            onChange={(e) => update(key, e.target.value)}
          >
            <option value="">全部</option>
            {options.map((v) => (
              <option key={v} value={v}>
                {eventLabels[v] || v}
              </option>
            ))}
          </select>
        ) : (
          <input
            id={id}
            key={identity + key}
            type={dateTime ? "datetime-local" : "text"}
            step={dateTime ? 1 : undefined}
            defaultValue={
              dateTime && value && Number.isFinite(Date.parse(value))
                ? new Date(Date.parse(value) + 8 * 3600000)
                    .toISOString()
                    .slice(0, 19)
                : dateTime
                  ? ""
                  : value
            }
            placeholder={
              dateTime
                ? undefined
                : key === "resourceCanonicalId"
                  ? "可选：完整资源标识"
                  : "可选：来源名称"
            }
            onBlur={(e) => {
              const raw = e.target.value;
              if (!dateTime) {
                if (raw !== value) update(key, raw);
                return;
              }
              const at = raw ? Date.parse(raw + "+08:00") : NaN;
              if (raw && !Number.isFinite(at)) {
                setError(new Error("请选择有效的起止时间。"));
                return;
              }
              const next = raw ? new Date(at).toISOString() : "";
              if (next !== value) update(key, next);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") e.currentTarget.blur();
            }}
          />
        )}
      </div>
    );
  };
  return (
    <div className="v12-event-page">
      <PageHeading
        title={incidents ? "故障处理" : "故障告警"}
        description={
          incidents
            ? "故障聚合相关告警，在同一工作区完成调查、处置和验证。"
            : management
              ? "规则、静默和通知分别管理；来源告警状态保持原始事实。"
              : "区分当前触发与历史恢复记录，保留来源和关联故障。"
        }
        extra={
          !management ? (
            <>
              {!incidents && (
                <Button
                  disabled={!rows.length || q.isError}
                  loading={exporting}
                  onClick={() => void exportPage()}
                >
                  导出本页
                </Button>
              )}
              <Button onClick={() => void q.refetch()}>刷新</Button>
            </>
          ) : undefined
        }
      />
      {!incidents && (
        <div className="v12-event-navigation">
          <button
            className={!management ? "active" : ""}
            onClick={() => {
              const n = new URLSearchParams(url);
              n.delete("section");
              setUrl(n);
            }}
          >
            告警记录
          </button>
          {[
            ["rules", "规则关联"],
            ["silences", "静默与维护"],
            ["channels", "通知管理"],
          ].map(([section, title]) => (
            <button
              key={section}
              className={management === section ? "active" : ""}
              disabled={!auth.session?.roles?.includes("platform_admin")}
              title={
                !auth.session?.roles?.includes("platform_admin")
                  ? "需要平台管理员权限"
                  : undefined
              }
              onClick={() => {
                const n = new URLSearchParams(url);
                n.set("section", section);
                setUrl(n);
              }}
            >
              {title}
            </button>
          ))}
        </div>
      )}
      <div className="v12-event-scope">
        <span>{clusterName}</span>
        <code>{cluster}</code>
        <span>/</span>
        <span>Asia/Shanghai · UTC+08:00</span>
      </div>
      {management ? (
        auth.session?.roles?.includes("platform_admin") ? (
          <NotificationsPage embedded view={management} />
        ) : (
          <Alert
            type="warning"
            title="需要平台管理员权限"
            description="运维操作员与平台管理员分别授权。"
          />
        )
      ) : (
        <>
          <AssistantDrillNotice />
          {error && <QueryState loading={false} error={error} />}
          <section className="v12-event-card">
            <div className="v12-event-card-head">
              {incidents ? (
                <h2>故障列表</h2>
              ) : (
                <div className="v12-event-actions">
                  <Button
                    type={filterState === "firing" ? "primary" : "default"}
                    onClick={() => update("state", "firing")}
                  >
                    当前告警
                  </Button>
                  <Button
                    type={filterState === "resolved" ? "primary" : "default"}
                    onClick={() => update("state", "resolved")}
                  >
                    历史告警
                  </Button>
                </div>
              )}
            </div>
            <div className="v12-event-filters">
              {field(
                "state",
                "状态",
                incidents
                  ? [
                      "open",
                      "acknowledged",
                      "investigating",
                      "mitigating",
                      "suppressed",
                      "resolved",
                      "closed",
                    ]
                  : ["firing", "resolved"],
              )}
              {field("severity", "严重度", [
                "critical",
                "warning",
                "info",
                "unknown",
              ])}
              {incidents
                ? field("rcaStatus", "分析状态", [
                    "confirmed",
                    "probable",
                    "unresolved",
                  ])
                : field("sourceSystem", "来源")}
              {field(
                incidents ? "openedFrom" : "observedFrom",
                incidents ? "登记时间从" : "观测时间从",
                undefined,
                true,
              )}
              {field(
                incidents ? "openedTo" : "observedTo",
                "至",
                undefined,
                true,
              )}
              <Button
                onClick={() => {
                  const n = new URLSearchParams(url);
                  for (const k of [
                    "state",
                    "severity",
                    "sourceSystem",
                    "rcaStatus",
                    "resourceCanonicalId",
                    "openedFrom",
                    "openedTo",
                    "observedFrom",
                    "observedTo",
                    "cursor",
                  ])
                    n.delete(k);
                  setUrl(n);
                }}
              >
                重置
              </Button>
            </div>
            <details className="v12-event-more">
              <summary>资源范围筛选</summary>
              <div className="v12-event-filters">
                {field("resourceCanonicalId", "规范资源标识")}
              </div>
            </details>
            <QueryState
              loading={q.isPending && !!cluster}
              error={q.error}
              noScope={!cluster || invalid}
              retry={() => void q.refetch()}
            >
              {Object.keys(record(meta)).some((k) => k !== "nextCursor") && (
                <EnvelopeMeta value={meta} />
              )}
              {rows.length === 0 ? (
                <div className="v12-event-empty">
                  <svg
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.55"
                    aria-hidden="true"
                  >
                    <circle cx="10" cy="10" r="6" />
                    <path d="m15 15 6 6" />
                  </svg>
                  <h3>当前筛选范围没有匹配记录</h3>
                  <p>
                    调整筛选条件或重置后重新读取；空结果不代表没有权限范围外的记录。
                  </p>
                </div>
              ) : (
                <div style={{ overflowX: "auto" }}>
                  <table className="v12-event-table">
                    <thead>
                      <tr>
                        {(incidents
                          ? [
                              "故障 / 编号",
                              "严重度",
                              "处理状态",
                              "根本原因分析",
                              "登记时间",
                              "操作",
                            ]
                          : [
                              "告警 / 编号",
                              "主资源",
                              "严重度",
                              "状态",
                              "发生 / 恢复",
                              "来源",
                              "操作",
                            ]
                        ).map((v) => (
                          <th key={v} scope="col">
                            {v}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((row) =>
                        incidents ? (
                          <tr key={text(row.incidentId)}>
                            <td>
                              <strong>
                                {typeof row.title === "string" && row.title
                                  ? row.title
                                  : label(row)}
                              </strong>
                              <div className="v12-event-meta">{`${text(row.incidentId)} · ${label(row)}`}</div>
                            </td>
                            <td>
                              <EventTag value={text(row.severity)} />
                            </td>
                            <td>
                              <EventTag value={text(row.state)} />
                            </td>
                            <td>
                              <EventTag value={text(row.rcaStatus)} />
                            </td>
                            <td>
                              {eventTime(row.createdAt)}
                              <div className="v12-event-meta">
                                {eventDate(row.createdAt)}
                              </div>
                            </td>
                            <td>
                              <Link
                                className="v12-event-link"
                                to={
                                  "/events/incidents/" +
                                  encodeURIComponent(text(row.incidentId))
                                }
                              >
                                进入处理 →
                              </Link>
                            </td>
                          </tr>
                        ) : (
                          <tr key={text(row.findingId)}>
                            <td>
                              <strong>{eventTitle(row, label(row))}</strong>
                              <div className="v12-event-meta">
                                {text(row.findingId)}
                              </div>
                            </td>
                            <td>
                              <Link
                                className="v12-event-link"
                                to={
                                  "/resources/detail?" +
                                  new URLSearchParams({
                                    clusterUid: cluster,
                                    canonicalId: text(row.resourceCanonicalId),
                                  })
                                }
                              >
                                {label(row)}
                              </Link>
                              <div className="v12-event-meta">
                                {row.namespace === ""
                                  ? "集群级资源"
                                  : text(row.namespace)}
                              </div>
                            </td>
                            <td>
                              <EventTag value={text(row.severity)} />
                            </td>
                            <td>
                              <EventTag value={text(row.lifecycleState)} />
                            </td>
                            <td>
                              {eventTime(row.startsAt)}
                              <div className="v12-event-meta">
                                {row.lifecycleState === "resolved"
                                  ? `恢复观测 ${eventTime(row.observedAt)}`
                                  : "尚未恢复"}
                              </div>
                            </td>
                            <td>
                              {text(
                                row.sourceSystem || row.sourceRegistrationId,
                              )}
                            </td>
                            <td>
                              <div className="v12-event-actions">
                                <button
                                  className="v12-event-link"
                                  onClick={() =>
                                    setSelected(text(row.findingId))
                                  }
                                >
                                  详情
                                </button>
                                <button
                                  className="v12-event-link"
                                  onClick={() =>
                                    setAlertLink({
                                      findingId: text(row.findingId),
                                      incidentId:
                                        typeof row.incidentId === "string"
                                          ? row.incidentId
                                          : "",
                                    })
                                  }
                                >
                                  关联 / 纠正故障
                                </button>
                                {typeof row.incidentId === "string" &&
                                  row.incidentId !== "" && (
                                    <Link
                                      className="v12-event-link"
                                      to={
                                        "/events/incidents/" +
                                        encodeURIComponent(text(row.incidentId))
                                      }
                                    >
                                      查看故障
                                    </Link>
                                  )}
                              </div>
                            </td>
                          </tr>
                        ),
                      )}
                    </tbody>
                  </table>
                </div>
              )}
              <div className="pagination">
                <span>{`本页 ${rows.length} 条 · 每页最多 50 条`}</span>
                <div>
                  <Button
                    disabled={!url.has("cursor")}
                    onClick={() => update("cursor", "")}
                  >
                    回到第一页
                  </Button>{" "}
                  <Button
                    disabled={!record(meta).nextCursor}
                    onClick={() =>
                      update("cursor", text(record(meta).nextCursor))
                    }
                  >
                    下一页
                  </Button>
                </div>
              </div>
            </QueryState>
          </section>
          {!incidents && (
            <div className="v12-event-note">
              <span>告警恢复由来源观测决定，不通过本页手动改写。</span>
              <span>告警恢复不等于故障已关闭</span>
            </div>
          )}
          {selected && !q.isError && !q.isFetching && (
            <FindingDrawer
              key={identity + selected}
              findingId={selected}
              clusterName={clusterName}
              resourceName={label(
                rows.find((r) => text(r.findingId) === selected) || {},
              )}
              scopeKey={scopeKey}
              onClose={() => setSelected(null)}
              onAssociate={(findingId, incidentId) =>
                setAlertLink({ findingId, incidentId })
              }
            />
          )}
          <AlertLinkDialog
            open={!!alertLink}
            findingId={alertLink?.findingId || ""}
            currentIncidentId={alertLink?.incidentId || ""}
            clusterUid={cluster}
            onClose={() => setAlertLink(null)}
          />
        </>
      )}
    </div>
  );
}
