import { Button } from "antd";
import { Link } from "react-router-dom";
import type { IncidentV2 } from "../../api/generated/models";
import { eventTime } from "./presentation";
export function IncidentContext({
  incident,
  clusterName,
  resourceName,
  findingCount,
  assistantHref,
  onGraph,
}: {
  incident: IncidentV2;
  clusterName: string;
  resourceName: string;
  findingCount: number;
  assistantHref: string;
  onGraph: () => void;
}) {
  return (
    <aside className="v12-incident-context">
      <section className="v12-event-card">
        <header className="v12-event-card-head">
          <h2>故障上下文</h2>
        </header>
        <div className="v12-incident-body">
          <dl>
            <dt>所属集群</dt>
            <dd>{clusterName}</dd>
            <dt>主资源</dt>
            <dd>
              <Link
                to={
                  "/resources/detail?canonicalId=" +
                  encodeURIComponent(incident.resourceCanonicalId)
                }
              >
                {resourceName}
              </Link>
            </dd>
            <dt>命名空间</dt>
            <dd>{incident.namespace || "集群级资源"}</dd>
            <dt>关联告警</dt>
            <dd>{`本页 ${findingCount} 条`}</dd>
            <dt>分析版本</dt>
            <dd>
              {incident.currentRcaRevision > 0
                ? `第 ${incident.currentRcaRevision} 版`
                : "尚无分析版本"}
            </dd>
            <dt>更新时间</dt>
            <dd>{eventTime(incident.updatedAt)}</dd>
          </dl>
        </div>
        <div className="v12-incident-body">
          <Link to={assistantHref}>
            <Button type="primary" block>
              带上下文询问 AI
            </Button>
          </Link>
          <Button block onClick={onGraph}>
            查看资源关系
          </Button>
        </div>
      </section>
    </aside>
  );
}
