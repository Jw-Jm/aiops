import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Button, Space } from "antd";
import { Link, useSearchParams } from "react-router-dom";
import {
  getResources,
  getResourceNeighbors,
  getResourceByCanonicalID,
} from "../api/generated/platform";
import type { ResourceEntityV2 } from "../api/generated/models";
import { checked, requestOptions } from "../api/client";
import { useOperationalCluster } from "../app/ClusterContext";
import { PageHeading } from "../components/PageHeading";
import { QueryState } from "../components/QueryState";
import { EnvelopeMeta } from "../components/EnvelopeMeta";
import { displayTime } from "../components/data";
import { StatusPill } from "../components/v12/primitives";
import { Note } from "../components/v12/primitives";
import { V12Drawer } from "../components/v12/Layer";
import { TopologySvg } from "../features/graph/TopologySvg";
import { AskAssistantEntry } from "../features/assistant/AskAssistantEntry";

// 关系说明由真实边类型映射；未知类型按原词呈现，不虚构语义。
const relationLabels: Record<string, string> = {
  owned_by: "工作负载归属",
  scheduled_on: "运行节点",
  selected_by: "服务关联",
  discovered_as: "服务关联",
};

function healthPill(node: ResourceEntityV2) {
  const health = String(node.attributes?.health ?? "unknown");
  const tone =
    health === "normal"
      ? "success"
      : health === "abnormal"
        ? "danger"
        : "neutral";
  return (
    <StatusPill
      value={health}
      label={
        health === "normal" ? "正常" : health === "abnormal" ? "异常" : "未知"
      }
      tone={tone as "success" | "danger" | "neutral"}
    />
  );
}

export function TopologyPage() {
  const { clusterUid, invalid, scopeKey, candidates } = useOperationalCluster();
  const clusterName =
    candidates?.find((c) => c.clusterUid === clusterUid)?.displayName ||
    clusterUid;
  return (
    <QueryState loading={false} error={null} noScope={!clusterUid || invalid}>
      <TopologyWorkspace key={scopeKey} cluster={clusterUid} clusterName={clusterName} />
    </QueryState>
  );
}

function TopologyWorkspace({
  cluster,
  clusterName,
}: {
  cluster: string;
  clusterName: string;
}) {
  const [url, setUrl] = useSearchParams();
  const requested = url.get("canonicalId") || "";
  const depth = url.get("graphDepth") === "1" ? 1 : 2;
  const listView = url.get("graphView") === "list";
  const [selected, setSelected] = useState<ResourceEntityV2>();
  const candidates = useInfiniteQuery({
    queryKey: ["topology-roots", cluster],
    initialPageParam: "",
    queryFn: ({ signal, pageParam }) =>
      checked(
        getResources(
          { clusterUid: cluster, limit: 50, cursor: pageParam || undefined },
          requestOptions(signal),
        ),
      ),
    getNextPageParam: (page) =>
      typeof page.meta.nextCursor === "string" && page.meta.nextCursor
        ? page.meta.nextCursor
        : undefined,
  });
  const roots = candidates.data?.pages.flatMap((page) => page.data) ?? [];
  const rootId = requested || roots[0]?.canonicalId || "";
  // Resolve explicit links through the current cluster's authorized list, including roots outside the first page.
  const root = useQuery({
    queryKey: ["topology-root", cluster, rootId],
    enabled: !!rootId,
    queryFn: ({ signal }) =>
      checked(
        getResources(
          { clusterUid: cluster, canonicalIds: [rootId], limit: 1 },
          requestOptions(signal),
        ),
      ),
  });
  const entity = root.data?.data[0];
  const neighbors = useQuery({
    queryKey: ["topology-neighbors", cluster, entity?.canonicalId, depth],
    enabled: !!entity && !root.isError,
    queryFn: ({ signal }) =>
      checked(
        getResourceNeighbors(
          {
            canonicalId: entity!.canonicalId,
            depth,
            maxNodes: 200,
            maxEdges: 400,
          },
          requestOptions(signal),
        ),
      ),
  });
  const graph = neighbors.data?.data;
  const detail = useQuery({
    queryKey: ["topology-detail", cluster, selected?.canonicalId],
    enabled: !!selected && !neighbors.isError && !root.isError,
    queryFn: ({ signal }) =>
      checked(
        getResourceByCanonicalID(
          { canonicalId: selected!.canonicalId },
          requestOptions(signal),
        ),
      ),
  });
  const change = (key: string, value: string) => {
    const next = new URLSearchParams(url);
    next.set("clusterUid", cluster);
    next.set(key, value);
    setSelected(undefined);
    setUrl(next);
  };
  const choices =
    entity && !roots.some((node) => node.canonicalId === entity.canonicalId)
      ? [entity, ...roots]
      : roots;
  // 同名同类型资源必须可区分：仅在出现同名冲突时为冲突项补命名空间后缀。
  const labelCounts = new Map<string, number>();
  for (const node of choices) {
    const key = node.kind + " / " + node.name;
    labelCounts.set(key, (labelCounts.get(key) ?? 0) + 1);
  }
  const rootLabel = (node: ResourceEntityV2) => {
    const base = node.kind + " / " + node.name;
    return (labelCounts.get(base) ?? 1) > 1
      ? `${base} · ${node.namespace || "集群资源"}`
      : base;
  };
  const result = !root.isError && !neighbors.isError ? graph : undefined;
  const shownDetail = !detail.isError && !detail.isFetching ? detail.data?.data.nodes.find(
    (node) => node.canonicalId === selected?.canonicalId,
  ) : undefined;
  // 每个邻居的边类型：关系说明的依据；多条边取第一条真实观测。
  const edgeKind = (canonicalId: string) =>
    graph?.edges.find(
      (edge) =>
        edge.from === (entity?.canonicalId ?? "") &&
        edge.to === canonicalId,
    )?.kind ?? graph?.edges.find((edge) => edge.to === canonicalId)?.kind;
  const relationOf = (node: ResourceEntityV2) => {
    if (node.canonicalId === (entity?.canonicalId ?? rootId)) return "根资源";
    const kind = edgeKind(node.canonicalId);
    return kind ? (relationLabels[kind] ?? kind) : "授权邻居";
  };
  return (
    <div className="v12-topology-page">
      <PageHeading
        title="关系拓扑"
        description="从一个资源出发查看依赖、归属与影响，不推断未经验证的因果。"
        extra={
          <Button
            disabled={!entity || root.isError || neighbors.isError}
            onClick={() => setSelected(entity)}
          >
            查看根资源
          </Button>
        }
      />
      <div className="v12-catalog-scope">
        <span>
          <i aria-hidden="true" />
          {clusterName}
        </span>
        <code>{cluster}</code>
        <span> / </span>
        <span>Asia/Shanghai · UTC+08:00</span>
        <span className="v12-scope-grow" />
        {graph ? <span>快照 {displayTime(graph.collectedAt)}</span> : null}
      </div>
      <section className="v12-topology-card">
        <header className="v12-topology-card-head">
          <h2>关系范围</h2>
        </header>
        <div className="v12-topology-toolbar">
          <label>
            根资源{" "}
            <select
              aria-label="根资源"
              value={rootId}
              onChange={(event) => change("canonicalId", event.target.value)}
            >
              {!entity && requested && (
                <option value={requested}>核对指定资源</option>
              )}
              {choices.map((node) => (
                <option key={node.canonicalId} value={node.canonicalId}>
                  {rootLabel(node)}
                </option>
              ))}
            </select>
          </label>
          <label>
            关系深度{" "}
            <select
              aria-label="关系深度"
              value={depth}
              onChange={(event) => change("graphDepth", event.target.value)}
            >
              <option value="1">1 层</option>
              <option value="2">2 层</option>
            </select>
          </label>
          {candidates.hasNextPage && (
            <Button
              loading={candidates.isFetchingNextPage}
              onClick={() => void candidates.fetchNextPage()}
            >
              更多根资源
            </Button>
          )}
          <Button
            disabled={!entity}
            loading={root.isFetching || neighbors.isFetching}
            onClick={async () => {
              setSelected(undefined);
              const response = await root.refetch();
              if (!response.isError && response.data?.data.length)
                void neighbors.refetch();
            }}
          >
            刷新关系
          </Button>
          <div className="v12-topology-modes" aria-label="拓扑展示方式">
            <button
              className={!listView ? "active" : ""}
              aria-pressed={!listView}
              onClick={() => change("graphView", "graph")}
            >
              关系图
            </button>
            <button
              className={listView ? "active" : ""}
              aria-pressed={listView}
              onClick={() => change("graphView", "list")}
            >
              关系列表
            </button>
          </div>
        </div>
        <QueryState
          loading={candidates.isPending || (!!rootId && root.isPending)}
          error={root.error || candidates.error}
          empty={!rootId || (root.isSuccess && !entity)}
          retry={() => {
            void candidates.refetch();
            if (rootId) void root.refetch();
          }}
        >
          <div className="v12-topology-body">
            {candidates.data?.pages.map((page, index) =>
              page.meta.partial ||
              (Array.isArray(page.meta.degradedSources) &&
                page.meta.degradedSources.length) ? (
                <EnvelopeMeta key={index} value={page.meta} />
              ) : null,
            )}
            <QueryState
              loading={neighbors.isPending}
              error={neighbors.error}
              retry={() => void neighbors.refetch()}
            >
              {result && (
                <>
                  <EnvelopeMeta value={result} />
                  <p className="v12-topology-summary">
                    {`${result.nodes.length} 个节点 · ${result.edges.length} 条关系 · 图版本 ${result.graphRevision.ownerEpoch}/${result.graphRevision.graphGeneration}${result.budgets.truncated ? " · 已达查询预算，结果截断" : ""}`}
                  </p>
                  {result.edges.length === 0 ? (
                    <p className="v12-topology-summary">
                      当前仅有资源投影，没有可用的关系数据。
                    </p>
                  ) : null}
                  {listView ? (
                    <table className="v12-topology-table">
                      <thead>
                        <tr>
                          <th scope="col">资源</th>
                          <th scope="col">类型</th>
                          <th scope="col">关系说明</th>
                          <th scope="col">状态</th>
                        </tr>
                      </thead>
                      <tbody>
                        {result.nodes.map((node) => (
                          <tr key={node.canonicalId}>
                            <td>
                              <button
                                className="link"
                                onClick={() => setSelected(node)}
                              >
                                {node.name}
                              </button>
                            </td>
                            <td>{node.kind}</td>
                            <td>{relationOf(node)}</td>
                            <td>{healthPill(node)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  ) : (
                    <TopologySvg
                      key={rootId + ":" + depth}
                      nodes={result.nodes}
                      edges={result.edges}
                      rootId={rootId}
                      select={setSelected}
                    />
                  )}
                </>
              )}
            </QueryState>
          </div>
        </QueryState>
      </section>
      <details className="v12-implementation">
        <summary>功能实现范围说明</summary>
        <p>
          采用资源邻居和影响范围合同，以根资源与限定深度为边界。不提供跨集群全景服务地图、完整链路追踪或任意图查询。
        </p>
      </details>
      <V12Drawer
        open={!!selected && !root.isError && !neighbors.isError}
        title={selected?.name || "资源详情"}
        rootClassName="v12-topology-layer"
        onClose={() => setSelected(undefined)}
        footer={
          shownDetail && !detail.isError ? (
            <div className="v12-layer-footer">
              <Link
                to={
                  "/resources/detail?" +
                  new URLSearchParams({
                    clusterUid: cluster,
                    canonicalId: shownDetail.canonicalId,
                  })
                }
              >
                <Button type="primary">进入资源详情</Button>
              </Link>
              <AskAssistantEntry
                entry={{
                  clusterUid: cluster,
                  canonicalId: shownDetail.canonicalId,
                  mode: "troubleshoot",
                }}
                label="发起排查"
              />
            </div>
          ) : null
        }
      >
        {shownDetail ? (
          <>
            <div className="v12-topology-pills">
              {healthPill(shownDetail)}
              <span className="v12-tag">{shownDetail.kind}</span>
            </div>
            <div className="v12-topology-rule" />
            <dl className="v12-key-values">
              <div>
                <dt>所属集群</dt>
                <dd>{clusterName}</dd>
              </div>
              <div>
                <dt>命名空间</dt>
                <dd>{shownDetail.namespace || "集群级资源"}</dd>
              </div>
              {shownDetail.attributes?.summary != null && (
                <div>
                  <dt>状态摘要</dt>
                  <dd>{String(shownDetail.attributes.summary)}</dd>
                </div>
              )}
              <div>
                <dt>资源 UID</dt>
                <dd>
                  <span className="v12-mono">{shownDetail.stableId}</span>
                </dd>
              </div>
              <div>
                <dt>唯一资源标识</dt>
                <dd>
                  <span className="v12-mono">{shownDetail.canonicalId}</span>
                </dd>
              </div>
              <div>
                <dt>数据来源</dt>
                <dd>{shownDetail.sourceRefs.join(" / ")}</dd>
              </div>
              <div>
                <dt>最近观测</dt>
                <dd>{displayTime(shownDetail.lastObservedAt)}</dd>
              </div>
            </dl>
            <Note>资源关系表示关联与依赖，不能单独证明因果。</Note>
          </>
        ) : (
          <QueryState
            loading={detail.isPending}
            error={detail.error}
            empty={detail.isSuccess && !shownDetail}
            retry={() => void detail.refetch()}
          />
        )}
      </V12Drawer>
    </div>
  );
}
