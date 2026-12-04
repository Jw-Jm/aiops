import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { Link } from "react-router-dom";
import { getFinding } from "../../api/generated/platform";
import { checked, requestOptions } from "../../api/client";
import { QueryState } from "../../components/QueryState";
import { V12Drawer } from "../../components/v12/Layer";
import { Note } from "../../components/v12/primitives";
import { record, text, displayTime, publicValue } from "../../components/data";
import { EventTag, eventTime, eventTitle } from "./presentation";

export function FindingDrawer({
  findingId,
  clusterName,
  resourceName,
  scopeKey,
  onClose,
  onAssociate,
}: {
  findingId: string;
  clusterName: string;
  resourceName: string;
  scopeKey: string;
  onClose: () => void;
  onAssociate: (findingId: string, incidentId: string) => void;
}) {
  const [tab, setTab] = useState("summary");
  const q = useQuery({
    queryKey: ["finding-detail", scopeKey, findingId],
    queryFn: ({ signal }) =>
      checked(getFinding(findingId, requestOptions(signal))),
  });
  const current = record(record(q.data).data);
  const row =
    !q.isError && !q.isFetching && current.findingId === findingId
      ? current
      : undefined;
  const title = row ? eventTitle(row, resourceName) : "告警详情";
  return (
    <V12Drawer
      open
      title={title}
      onClose={onClose}
      rootClassName="v12-event-layer"
      footer={
        row ? (
          <div className="v12-layer-footer">
            {typeof row.incidentId === "string" && row.incidentId !== "" && (
              <Link
                to={
                  "/events/incidents/" +
                  encodeURIComponent(text(row.incidentId))
                }
              >
                <Button type="primary">进入关联故障</Button>
              </Link>
            )}
            <Button
              onClick={() =>
                onAssociate(
                  findingId,
                  typeof row.incidentId === "string" ? row.incidentId : "",
                )
              }
            >
              关联 / 纠正故障
            </Button>
          </div>
        ) : null
      }
    >
      <QueryState
        loading={q.isPending || q.isFetching}
        error={q.error}
        empty={q.isSuccess && !q.isFetching && !row}
        retry={() => void q.refetch()}
      >
        {row && (
          <div>
            <div className="v12-event-tabs" role="tablist">
              {[
                ["summary", "告警概况"],
                ["timeline", "状态时间线"],
                ["raw", "原始数据"],
              ].map(([k, v]) => (
                <button
                  key={k}
                  role="tab"
                  aria-selected={tab === k}
                  className={tab === k ? "active" : ""}
                  onClick={() => setTab(k)}
                >
                  {v}
                </button>
              ))}
            </div>
            {tab === "summary" ? (
              <dl className="v12-key-values">
                {Object.entries({
                  编号: text(row.findingId),
                  严重度: <EventTag value={text(row.severity)} />,
                  当前状态: <EventTag value={text(row.lifecycleState)} />,
                  主资源: resourceName || text(row.resourceCanonicalId),
                  所属集群: clusterName,
                  命名空间:
                    row.namespace === "" ? "集群级资源" : text(row.namespace),
                  数据来源: text(row.sourceSystem || row.sourceRegistrationId),
                  首次发现: displayTime(row.startsAt),
                  最近观测: displayTime(row.observedAt),
                  恢复观测: row.lifecycleState === "resolved"
                    ? displayTime(row.observedAt)
                    : "尚未恢复",
                  ...(row.incidentId ? { 关联故障: text(row.incidentId) } : {}),
                }).map(([k, v]) => (
                  <div key={k}>
                    <dt>{k}</dt>
                    <dd>{v}</dd>
                  </div>
                ))}
              </dl>
            ) : tab === "timeline" ? (
              <div className="v12-event-timeline">
                <div>
                  <time>{eventTime(row.startsAt)}</time>
                  <h3>来源首次报告异常</h3>
                  <p>{text(row.sourceSystem || row.sourceRegistrationId)}</p>
                </div>
                {row.lifecycleState === "resolved" && (
                  <div>
                    <time>{eventTime(row.observedAt)}</time>
                    <h3>来源观测为已恢复</h3>
                    <p>{text(row.sourceSystem || row.sourceRegistrationId)}</p>
                  </div>
                )}
              </div>
            ) : (
              <pre className="v12-event-code">
                {JSON.stringify(publicValue(row), null, 2)}
              </pre>
            )}
            {row.timeReliable === false && (
              <Note>
                来源时间不可靠；以上来源时间不能作为精确发生时间证明。
              </Note>
            )}
          </div>
        )}
      </QueryState>
    </V12Drawer>
  );
}
