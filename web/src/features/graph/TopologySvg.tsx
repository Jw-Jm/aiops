import { useState } from "react";
import type { ResourceEntityV2 } from "../../api/generated/models";

// Deterministic SVG rendering of the neighbour star graph. Geometry is frozen
// V1.2 prototype geometry (176x58 node boxes, root centre (400,170), fixed
// slots, straight centre-to-centre edges, 800x350 viewBox): identical input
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

export function TopologySvg({
  nodes,
  rootId,
  select,
}: {
  nodes: ResourceEntityV2[];
  rootId: string;
  select: (node: ResourceEntityV2) => void;
}) {
  const [transform, setTransform] = useState("translate(0,0) scale(1)");
  const rows = nodes.slice(0, 1 + SLOTS.length);
  const slots = rows
    .slice(1)
    .map((_, index) => SLOTS[index % SLOTS.length]);
  const points = [ROOT, ...slots];
  const label = (health: unknown) =>
    health === "normal" ? "正常" : health === "abnormal" ? "异常" : "未知";
  const zoom = (factor: number) => {
    const match = /scale\(([\d.]+)\)/.exec(transform);
    const next = Math.min(2.5, Math.max(0.15, Number(match?.[1] ?? 1) * factor));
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
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        role="img"
        aria-label="当前集群资源关系图，点击节点查看详情"
      >
        <g transform={transform}>
          {slots.map(([x, y], index) => (
            <path
              key={index}
              d={`M${ROOT[0]} ${ROOT[1]} L${x} ${y}`}
              stroke="#d6d7e8"
              strokeWidth={1.5}
            />
          ))}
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
                />
                <text className="graph-node-label" x={x} y={y - 2} textAnchor="middle">
                  {node.name}
                </text>
                <text className="graph-node-sub" x={x} y={y + 16} textAnchor="middle">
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
