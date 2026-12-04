import { useEffect, useRef, useState, useMemo } from "react";
import cytoscape from "cytoscape";
import "./graph-view.css";
import { Alert, Button, Select, Space, Table } from "antd";
import { Link } from "react-router-dom";
import type {
  DiagnosticGraphSnapshotV2,
  ResourceEntityV2,
  ResourceRelationV2,
} from "../../api/generated/models";
import { record, list, text } from "../../components/data";
import { V12Drawer } from "../../components/v12/Layer";
import { AskAssistantEntry } from "../assistant/AskAssistantEntry";
import { Details, FullText } from "../../components/Details";
import { EnvelopeMeta } from "../../components/EnvelopeMeta";
import { Status } from "../../components/Status";
import { TopologySvg } from "./TopologySvg";
import { GraphLegend, relationClass } from "./legend";
import { edgeExpired, graphWithinBudget } from "./layout";
export function GraphView({
  value,
  scopeKey,
  incidentId,
  rootCanonicalId = "",
  onExpand,
  canExpand,
  expanding = false,
  expandLabel = "展开一层关系",
}: {
  value: unknown;
  scopeKey: string;
  incidentId?: string;
  rootCanonicalId?: string;
  onExpand?: (id: string) => void;
  canExpand?: (id: string) => boolean;
  expanding?: boolean;
  expandLabel?: string;
}) {
  const graph = value as DiagnosticGraphSnapshotV2 | undefined;
  const [selection, setSelection] = useState<{
    item: unknown;
    scopeKey: string;
    snapshot: unknown;
  }>();
  const selected =
    selection?.scopeKey === scopeKey && selection.snapshot === value
      ? selection.item
      : undefined;
  const setSelected = (item: unknown) =>
    setSelection(
      item === undefined ? undefined : { item, scopeKey, snapshot: value },
    );
  const selectedNode = record(selected);
  const selectedId =
    typeof selectedNode.canonicalId === "string"
      ? selectedNode.canonicalId
      : "";
  const selectedCluster =
    typeof selectedNode.scope === "string" ? selectedNode.scope : "";
  const [pathStart, setPathStart] = useState<string>();
  const [pathEnd, setPathEnd] = useState<string>();
  const [pathNote, setPathNote] = useState("");
  const [mode, setMode] = useState("graph");
  const [now, setNow] = useState(Date.now());
  const previous = useRef<
    { scopeKey: string; epoch: number; generation: number } | undefined
  >(undefined);
  const nodes = graph?.nodes || [];
  const edges = graph?.edges || [];
  const budget = record(graph?.budgets);
  const depth = typeof budget.maxDepth === "number" ? budget.maxDepth : 2;
  const allowed = graphWithinBudget(nodes.length, depth);
  const rev = record(graph?.graphRevision);
  const epoch = Number(rev.ownerEpoch);
  const generation = Number(rev.graphGeneration);
  const stale =
    previous.current &&
    previous.current.scopeKey === scopeKey &&
    (epoch < previous.current.epoch ||
      (epoch === previous.current.epoch &&
        generation < previous.current.generation));
  useEffect(() => {
    if (!stale && Number.isFinite(epoch) && Number.isFinite(generation))
      previous.current = { scopeKey, epoch, generation };
  }, [scopeKey, epoch, generation, stale]);
  useEffect(() => {
    const ids = new Set(nodes.map((n) => n.canonicalId));
    if (pathStart && !ids.has(pathStart)) {
      setPathStart(undefined);
      setPathNote("路径起点已删除，请重新选择。");
    }
    if (pathEnd && !ids.has(pathEnd)) {
      setPathEnd(undefined);
      setPathNote("路径终点已删除，请重新选择。");
    }
    const chosen = record(selected);
    if (typeof chosen.canonicalId === "string" && !ids.has(chosen.canonicalId))
      setSelected(undefined);
  }, [value]);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 15000);
    return () => clearInterval(id);
  }, []);
  const critical = useMemo(() => {
    const selectedNodes = new Set<string>(),
      selectedEdges = new Set<number>();
    if (!pathStart || !pathEnd || !allowed || stale)
      return { nodes: selectedNodes, edges: selectedEdges, reachable: false };
    const ids = new Set(nodes.map((node) => node.canonicalId));
    if (!ids.has(pathStart) || !ids.has(pathEnd))
      return { nodes: selectedNodes, edges: selectedEdges, reachable: false };
    const engine = cytoscape({
      headless: true,
      elements: [
        ...nodes.map((node) => ({ data: { id: node.canonicalId } })),
        ...edges
          .map((edge, index) => ({
            data: { id: `edge-${index}`, source: edge.from, target: edge.to },
          }))
          .filter(
            (edge) => ids.has(edge.data.source) && ids.has(edge.data.target),
          ),
      ],
    });
    try {
      const result = engine
        .elements()
        .dijkstra({ root: engine.getElementById(pathStart), directed: false });
      const finish = engine.getElementById(pathEnd);
      const reachable = Number.isFinite(result.distanceTo(finish));
      if (reachable)
        result.pathTo(finish).forEach((item) => {
          const id = item.id();
          if (item.isNode()) selectedNodes.add(id);
          else selectedEdges.add(Number(id.slice(5)));
        });
      return { nodes: selectedNodes, edges: selectedEdges, reachable };
    } finally {
      engine.destroy();
    }
  }, [value, pathStart, pathEnd, allowed, stale]);
  function highlight() {
    if (!pathStart || !pathEnd || stale) return;
    setPathNote(
      critical.reachable
        ? "已高亮选定节点间的最短关系路径；请结合证据核对诊断意义。"
        : "两节点之间没有可达关系；孤立节点或断开图不会虚构路径。",
    );
  }
  if (!graph) return <Alert showIcon type="info" title="没有可用图谱数据" />;
  if (stale)
    return (
      <Alert
        showIcon
        type="warning"
        title="收到过期图谱版本，请重新查询"
        description="此结果早于当前查询已收到的版本，暂不展示节点和关系，避免依据过期数据操作。"
      />
    );
  return (
    <>
      <EnvelopeMeta value={graph} />
      {!allowed && (
        <Alert
          showIcon
          type="warning"
          title="超过 200 节点或深度 2 的展示预算"
          description="请缩小查询范围，或使用当前受控列表；前端不会自动全量扩展。"
        />
      )}
      <Space wrap className="status-note">
        <span>
          {nodes.length} 节点 · {edges.length} 关系 · 深度 ≤ 2
        </span>
        <Select
          aria-label="图谱展示方式"
          value={mode}
          onChange={setMode}
          options={[
            { value: "graph", label: "关系图" },
            { value: "list", label: "列表（键盘可达）" },
          ]}
        />
        <span>虚线=动态关系（含未过期）；过期边额外淡化并标注已过期</span>
      </Space>
      {mode === "graph" && allowed && !stale && (
        <TopologySvg
          nodes={nodes}
          edges={edges}
          rootId={rootCanonicalId}
          select={setSelected}
          selectEdge={setSelected}
          highlightedNodes={critical.nodes}
          highlightedEdges={critical.edges}
          edgeNow={now}
        />
      )}
      <GraphLegend />
      <Space wrap className="status-note">
        <select
          aria-label="路径起点"
          className="v12-graph-picker"
          value={pathStart || ""}
          onChange={(event) => setPathStart(event.target.value || undefined)}
        >
          <option value="">选择路径起点</option>
          {nodes.slice(0, 200).map((node) => (
            <option key={node.canonicalId} value={node.canonicalId}>
              {node.name}
            </option>
          ))}
        </select>
        <select
          aria-label="路径终点"
          className="v12-graph-picker"
          value={pathEnd || ""}
          onChange={(event) => setPathEnd(event.target.value || undefined)}
        >
          <option value="">选择路径终点</option>
          {nodes.slice(0, 200).map((node) => (
            <option key={node.canonicalId} value={node.canonicalId}>
              {node.name}
            </option>
          ))}
        </select>
        <Button
          disabled={
            !pathStart || !pathEnd || mode !== "graph" || !allowed || !!stale
          }
          onClick={highlight}
        >
          高亮关系路径
        </Button>
        <span role="status">{pathNote}</span>
      </Space>
      <h3>节点</h3>
      <Select
        aria-label="键盘选择图节点"
        showSearch
        optionFilterProp="label"
        style={{ width: "100%", marginBottom: 12 }}
        options={nodes.slice(0, 200).map((n) => ({
          label: n.name + " · " + n.kind,
          value: n.canonicalId,
        }))}
        onChange={(id) => {
          setSelected(nodes.find((n) => n.canonicalId === id));
        }}
      />
      <Table<ResourceEntityV2>
        rowKey="canonicalId"
        pagination={{ pageSize: 20, showSizeChanger: false }}
        dataSource={nodes.slice(0, 200)}
        scroll={{ x: 600 }}
        columns={[
          {
            title: "节点",
            render: (_, n) => (
              <Link
                to={
                  "/resources/detail?" +
                  new URLSearchParams({
                    clusterUid: n.scope,
                    canonicalId: n.canonicalId,
                  })
                }
              >
                {n.name}
              </Link>
            ),
          },
          { title: "类型", dataIndex: "kind" },
          {
            title: "节点详情",
            render: (_, node) => (
              <Button
                aria-label={`查看节点 ${node.name}`}
                onClick={() => setSelected(node)}
              >
                查看节点
              </Button>
            ),
          },
          ...(onExpand
            ? [
                {
                  title: "查询关系",
                  render: (_: unknown, n: ResourceEntityV2) => (
                    <Button
                      loading={expanding}
                      disabled={
                        expanding ||
                        (canExpand ? !canExpand(n.canonicalId) : false)
                      }
                      onClick={() => onExpand(n.canonicalId)}
                    >
                      {expandLabel}
                    </Button>
                  ),
                },
              ]
            : []),
          {
            title: "完整标识",
            dataIndex: "canonicalId",
            render: (v) => (
              <details>
                <summary>查看标识</summary>
                <FullText value={v} />
              </details>
            ),
          },
        ]}
      />
      <h3>关系与来源</h3>
      <Table<ResourceRelationV2>
        rowKey={(e, i) => e.from + e.to + e.kind + i}
        dataSource={edges.slice(0, 400)}
        pagination={{ pageSize: 20, showSizeChanger: false }}
        scroll={{ x: 750 }}
        expandable={{ expandedRowRender: (e) => <Details value={e} /> }}
        columns={[
          {
            title: "关系",
            render: (_, e) => (
              <>
                {e.kind}
                <br />
                <span className="muted">
                  {
                    {
                      dynamic: "动态关系",
                      inferred: "推断关系",
                      explicit: "显式关系",
                      unknown: "未分类关系",
                    }[relationClass(e)]
                  }
                </span>
              </>
            ),
          },
          {
            title: "起点",
            render: (_, e) => (
              <span title={e.from}>
                {nodes.find((n) => n.canonicalId === e.from)?.name ??
                  "引用节点未在当前图中"}
              </span>
            ),
          },
          {
            title: "终点",
            render: (_, e) => (
              <span title={e.to}>
                {nodes.find((n) => n.canonicalId === e.to)?.name ??
                  "引用节点未在当前图中"}
              </span>
            ),
          },
          {
            title: "来源",
            render: (_, e) => (
              <details>
                <summary>来源登记与规则</summary>
                <FullText value={e.provenance.sourceRegistrationId} />
                <FullText value={e.provenance.ruleVersion} />
              </details>
            ),
          },
          { title: "置信度", render: (_, e) => e.confidence.toFixed(3) },
          {
            title: "观测时效",
            render: (_, e) => (
              <Status value={edgeExpired(e, now) ? "stale" : graph.freshness} />
            ),
          },
          {
            title: "动态有效期",
            render: (_, e) => (e.ttl === 0 ? "非动态关系" : e.ttl + " 秒"),
          },
        ]}
      />
      {selected && (
        <V12Drawer
          open
          title={
            selectedId
              ? typeof selectedNode.name === "string" && selectedNode.name
                ? selectedNode.name
                : "节点详情"
              : "关系详情"
          }
          rootClassName="v12-graph-layer"
          onClose={() => setSelected(undefined)}
        >
          <Details value={selected} columns={1} />
          {selectedId && selectedCluster && (
            <Space wrap>
              <Link
                to={
                  "/resources/detail?" +
                  new URLSearchParams({
                    canonicalId: selectedId,
                    clusterUid: selectedCluster,
                  })
                }
              >
                打开资源详情
              </Link>
              <AskAssistantEntry
                label="发起排查"
                entry={{
                  mode: "troubleshoot",
                  canonicalId: selectedId,
                  clusterUid: selectedCluster,
                }}
              />
              {incidentId && (
                <Link
                  to={
                    "/events/incidents/" +
                    encodeURIComponent(incidentId) +
                    "?" +
                    new URLSearchParams({
                      clusterUid: selectedCluster,
                      tab: "investigation",
                    })
                  }
                >
                  返回本故障调查
                </Link>
              )}
            </Space>
          )}
          {onExpand && typeof record(selected).canonicalId === "string" && (
            <Button
              disabled={
                expanding ||
                (canExpand
                  ? !canExpand(String(record(selected).canonicalId))
                  : false)
              }
              onClick={() => onExpand(String(record(selected).canonicalId))}
            >
              {expandLabel}
            </Button>
          )}
        </V12Drawer>
      )}
    </>
  );
}
