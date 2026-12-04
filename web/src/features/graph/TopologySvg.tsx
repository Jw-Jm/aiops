import { edgeExpired } from "./layout";
import { relationClass } from "./legend";
import { useState } from "react";
import type {
  ResourceEntityV2,
  ResourceGraphV2,
} from "../../api/generated/models";

// Deterministic SVG rendering of the authorized graph. Base geometry is frozen
// V1.2 prototype geometry (176x58 node boxes, root centre (400,170), fixed
// slots, straight centre-to-centre edges, 800x350 base viewBox; extra nodes
// extend in four-node bands): identical input
// always produces identical pixels, unlike a force-directed canvas layout.
const WIDTH = 800;
const HEIGHT = 350;
const NODE = { width: 176, height: 58, radius: 8 };
const ROOT: [number, number] = [400, 170];
const SLOTS: [number, number][] = [
  [180, 70],
  [620, 70],
  [180, 265],
  [620, 265],
];
// Frozen prototype slot assignment for the neighbour order the list renders.
const SLOT_OF_ROW = [0, 2, 1, 3];

export function TopologySvg({
  nodes,
  rootId,
  edges,
  select,
  selectEdge,
  highlightedNodes,
  highlightedEdges,
  edgeNow,
}: {
  nodes: ResourceEntityV2[];
  rootId: string;
  edges: ResourceGraphV2["edges"];
  select: (node: ResourceEntityV2) => void;
  selectEdge?: (edge: ResourceGraphV2["edges"][number]) => void;
  highlightedNodes?: ReadonlySet<string>;
  highlightedEdges?: ReadonlySet<number>;
  edgeNow?: number;
}) {
  const [transform, setTransform] = useState("translate(0,0) scale(1)");
  const root = nodes.find((node) => node.canonicalId === rootId);
  const neighbors = nodes.filter((node) => node.canonicalId !== rootId);
  const rows = root ? [root, ...neighbors] : neighbors;
  const points = rows.map((node, index): [number, number] => {
    if (node.canonicalId === rootId) return ROOT;
    const neighborIndex = root ? index - 1 : index;
    const [x, y] = SLOTS[SLOT_OF_ROW[neighborIndex % SLOTS.length]];
    return [x, y + Math.floor(neighborIndex / SLOTS.length) * 390];
  });
  const positions = new Map(
    rows.map((node, index) => [node.canonicalId, points[index]]),
  );
  const height = Math.max(HEIGHT, ...points.map(([, y]) => y + 85));
  const label = (health: unknown) =>
    health === "normal" ? "正常" : health === "abnormal" ? "异常" : "未知";
  const zoom = (factor: number) => {
    const match = /scale\(([\d.]+)\)/.exec(transform);
    const next = Math.min(
      2.5,
      Math.max(0.15, Number(match?.[1] ?? 1) * factor),
    );
    setTransform(`translate(0,0) scale(${next})`);
  };
  return (
    <div className="v12-topology-graph">
      <div className="v12-topology-zoom">
        <button aria-label="缩小关系图" onClick={() => zoom(1 / 1.2)}>
          −
        </button>
        <button onClick={() => setTransform("translate(0,0) scale(1)")}>
          重置
        </button>
        <button aria-label="放大关系图" onClick={() => zoom(1.2)}>
          +
        </button>
      </div>
      <svg
        viewBox={`0 0 ${WIDTH} ${height}`}
        style={{ height }}
        role="img"
        aria-label="当前集群资源关系图，点击节点查看详情"
      >
        <g transform={transform}>
          {edges.map((edge, index) => {
            const from = positions.get(edge.from),
              to = positions.get(edge.to);
            if (!from || !to) return null;
            const tone =
                edgeNow === undefined ? undefined : relationClass(edge),
              critical = highlightedEdges?.has(index);
            const expired = edgeNow !== undefined && edgeExpired(edge, edgeNow);
            return (
              <path
                key={index}
                d={`M${from[0]} ${from[1]} L${to[0]} ${to[1]}`}
                stroke={critical ? "#a56518" : "#d6d7e8"}
                strokeWidth={
                  critical
                    ? 4
                    : tone === "explicit"
                      ? 2.5
                      : ["dynamic", "inferred"].includes(tone || "")
                        ? 2
                        : 1.5
                }
                strokeDasharray={
                  expired || tone === "dynamic"
                    ? "6 4"
                    : tone === "inferred"
                      ? "2 4"
                      : undefined
                }
                opacity={expired ? 0.45 : 1}
                role={selectEdge ? "button" : undefined}
                tabIndex={selectEdge ? 0 : undefined}
                aria-label={selectEdge ? `查看关系 ${edge.kind}` : undefined}
                onClick={() => selectEdge?.(edge)}
                onKeyDown={(event) => {
                  if (
                    selectEdge &&
                    (event.key === "Enter" || event.key === " ")
                  ) {
                    event.preventDefault();
                    selectEdge(edge);
                  }
                }}
              />
            );
          })}
          {rows.map((node, index) => {
            const [x, y] = points[index];
            const selected = node.canonicalId === rootId;
            return (
              <g
                key={node.canonicalId}
                role="button"
                tabIndex={0}
                aria-label={"查看 " + node.name}
                onClick={() => select(node)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    select(node);
                  }
                }}
              >
                <rect
                  className={selected ? "graph-node selected" : "graph-node"}
                  x={x - NODE.width / 2}
                  y={y - NODE.height / 2}
                  width={NODE.width}
                  height={NODE.height}
                  rx={NODE.radius}
                  style={
                    highlightedNodes?.has(node.canonicalId)
                      ? { stroke: "#a56518", strokeWidth: 4 }
                      : undefined
                  }
                />
                <text
                  className="graph-node-label"
                  x={x}
                  y={y - 2}
                  textAnchor="middle"
                >
                  {node.name}
                </text>
                <text
                  className="graph-node-sub"
                  x={x}
                  y={y + 16}
                  textAnchor="middle"
                >
                  {node.kind} · {label(node.attributes?.health)}
                </text>
              </g>
            );
          })}
        </g>
      </svg>
    </div>
  );
}
