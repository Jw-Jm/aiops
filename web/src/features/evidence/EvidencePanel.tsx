import { useState } from "react";
import { stateLabel } from "../../components/presentation";
import { ObservationFacts } from "../../components/ObservationFacts";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { getIncidentEvidence, getEvidence } from "../../api/generated/platform";
import { checked, requestOptions } from "../../api/client";
import { QueryState } from "../../components/QueryState";
import { Details } from "../../components/Details";
import { text, displayTime } from "../../components/data";
import { Status } from "../../components/Status";
import { V12Drawer } from "../../components/v12/Layer";
import { useSearchParams } from "react-router-dom";
import { EvidenceCopyButton } from "./EvidenceCopyButton";
import { useOperationalCluster } from "../../app/ClusterContext";
import { useAuth } from "../../auth/AuthProvider";
import "../events/incident-regions.css";

export function EvidencePanel({ incidentId }: { incidentId: string }) {
  const [url, setUrl] = useSearchParams();
  const { scopeKey } = useOperationalCluster(),
    auth = useAuth();
  const identity = JSON.stringify([
    scopeKey,
    auth.session?.subject,
    auth.nativeSession?.sessionRef,
    incidentId,
  ]);
  const id = url.get("evidenceId"),
    cursor = url.get("evidenceCursor") || undefined;
  const [filter, setFilter] = useState(""),
    [kind, setKind] = useState("");
  const q = useQuery({
    queryKey: ["incident-evidence", incidentId, identity, cursor],
    queryFn: ({ signal }) =>
      checked(
        getIncidentEvidence(
          incidentId,
          { limit: 50, cursor },
          requestOptions(signal),
        ),
      ),
  });
  const detail = useQuery({
    queryKey: ["evidence", id, identity],
    enabled: !!id,
    queryFn: async ({ signal }) => {
      const response = await checked(getEvidence(id!, requestOptions(signal)));
      if (response.data.evidenceId !== id)
        throw new Error("证据身份与请求不一致，请重新读取");
      return response;
    },
  });
  const page = q.isError ? undefined : q.data;
  const rows =
    page?.data.filter(
      (row) =>
        (!kind || row.type === kind) &&
        (!filter ||
          [
            row.evidenceId,
            row.sourceSystem,
            row.type,
            row.resourceCanonicalId,
          ].some((value) =>
            String(value)
              .toLocaleLowerCase()
              .includes(filter.toLocaleLowerCase()),
          )),
    ) || [];
  const value =
    !detail.isError && !detail.isFetching && detail.data?.data.evidenceId === id
      ? detail.data.data
      : undefined;
  const move = (nextCursor?: string) => {
    const next = new URLSearchParams(url);
    if (nextCursor) next.set("evidenceCursor", nextCursor);
    else next.delete("evidenceCursor");
    next.delete("evidenceId");
    setUrl(next);
  };
  const close = () => {
    const next = new URLSearchParams(url);
    next.delete("evidenceId");
    setUrl(next);
  };
  return (
    <>
      <section className="v12-event-card">
        <header className="v12-evidence-head">
          <h2>故障证据</h2>
          <Button onClick={() => void q.refetch()}>刷新证据</Button>
        </header>
        <p className="v12-evidence-note">
          保留期限表示原始来源的可回放期限，不代表当前观测仍然有效；请结合观测窗口、来源和故障版本核对。
        </p>
        <div className="v12-evidence-filter">
          <label>
            筛选本页证据
            <input
              type="search"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              placeholder="编号、来源或资源标识"
            />
          </label>
          <label>
            证据类型
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="">全部</option>
              {[...new Set(page?.data.map((row) => row.type) || [])].map(
                (type) => (
                  <option key={type} value={type}>
                    {stateLabel(type)}
                  </option>
                ),
              )}
            </select>
          </label>
        </div>
        <QueryState
          loading={q.isPending}
          error={q.error}
          retry={() => void q.refetch()}
        >
          <div style={{ overflowX: "auto" }}>
            <table className="v12-event-table">
              <thead>
                <tr>
                  {["证据内容", "来源", "回放状态", "观测窗口", "操作"].map(
                    (label) => (
                      <th key={label}>{label}</th>
                    ),
                  )}
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={row.evidenceId}>
                    <td>
                      <strong>{stateLabel(row.type)}</strong>
                      <div className="v12-event-meta">{row.evidenceId}</div>
                    </td>
                    <td>{row.sourceSystem}</td>
                    <td>
                      <Status value={row.replayState} />
                    </td>
                    <td>
                      <div className="v12-evidence-window">
                        {displayTime(row.observedFrom)}
                        <br />
                        {displayTime(row.observedTo)}
                      </div>
                    </td>
                    <td>
                      <button
                        className="v12-event-link"
                        onClick={() => {
                          const next = new URLSearchParams(url);
                          next.set("evidenceId", row.evidenceId);
                          setUrl(next);
                        }}
                      >
                        查看证据
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {!rows.length && (
            <div className="v12-evidence-records">
              <p>
                本页没有匹配的可见证据，不能据此判断其他时间或范围没有异常。
              </p>
            </div>
          )}
          <p className="v12-evidence-note">{`本页匹配 ${rows.length} / ${page?.data.length || 0} 份 · 每页最多 50 份。来源保留期限请在证据详情中核对。`}</p>
          <div className="pagination">
            <span>仅展示当前授权范围内的证据</span>
            <div>
              <Button disabled={!cursor} onClick={() => move()}>
                回到第一页
              </Button>{" "}
              <Button
                disabled={!page?.meta.nextCursor}
                onClick={() => move(page?.meta.nextCursor)}
              >
                下一页
              </Button>
            </div>
          </div>
        </QueryState>
      </section>
      {id && (
        <V12Drawer
          title="证据详情"
          open
          onClose={close}
          rootClassName="v12-event-layer"
          footer={value ? <EvidenceCopyButton evidenceId={id} /> : null}
        >
          <QueryState
            loading={detail.isPending || detail.isFetching}
            error={detail.error}
            retry={() => void detail.refetch()}
          >
            {value && (
              <div id="evidence-detail">
                <dl className="v12-key-values">
                  {Object.entries({
                    编号: value.evidenceId,
                    类型: stateLabel(value.type),
                    数据来源: value.sourceSystem,
                    资源标识: value.resourceCanonicalId,
                    观测开始: displayTime(value.observedFrom),
                    观测结束: displayTime(value.observedTo),
                    来源时间可靠: value.timeReliable ? "是" : "否",
                    来源保留至: displayTime(value.sourceRetentionUntil),
                    回放状态: <Status value={value.replayState} />,
                  }).map(([label, content]) => (
                    <div key={label}>
                      <dt>{label}</dt>
                      <dd>{content}</dd>
                    </div>
                  ))}
                </dl>
                <h3>实际观测内容</h3>
                <ObservationFacts value={value.factSlice} />
                <details className="technical-details">
                  <summary>原始证据与完整编号</summary>
                  <Details value={value} />
                </details>
              </div>
            )}
          </QueryState>
        </V12Drawer>
      )}
    </>
  );
}
