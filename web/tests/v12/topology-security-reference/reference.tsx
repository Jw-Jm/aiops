// Independent static topology reference: no production imports, APIs, DOM reads or CSS harvesting.
import ReactDOM from "react-dom/client";
import { ConfigProvider, App, Button, Drawer, Space } from "antd";
import zhCN from "antd/locale/zh_CN";
import { PageVisualReferenceShell, referenceTheme } from "../page-visual-reference/Shell";
import data from "./data.json";
import "./topology-design.css";

const state = new URLSearchParams(location.search).get("state") || "SL-009";
const listView = state === "SL-127";
const drawerOpen = state === "SL-126";
const noop = () => {};
const when = (value: string) =>
  new Intl.DateTimeFormat("zh-CN", {
    dateStyle: "medium",
    timeStyle: "medium",
    timeZone: "Asia/Shanghai",
  }).format(new Date(value)) + " UTC+08:00";

function Pill({ value, label }: { value: string; label: string }) {
  const tone =
    value === "normal" ? "success" : value === "abnormal" ? "danger" : "neutral";
  return (
    <span className="v12-status" data-tone={tone}>
      <span aria-hidden="true">●</span>
      {label}
    </span>
  );
}

// Deterministic star layout from the declared geometry: root centre, fixed
// slots for neighbours, straight centre-to-centre edges.
function Graph() {
  const g = data.graphView;
  const rows = data.listRows;
  const slots = rows.slice(1).map((_, index) => g.slots[g.slotOfRow[index]]);
  const nodes = [g.root, ...slots];
  return (
    <div className="v12-topology-graph">
      <div className="v12-topology-zoom">
        <button aria-label="缩小关系图" onClick={noop}>−</button>
        <button onClick={noop}>重置</button>
        <button aria-label="放大关系图" onClick={noop}>+</button>
      </div>
      <svg
        viewBox={`0 0 ${g.width} ${g.height}`}
        role="img"
        aria-label="当前集群资源关系图，点击节点查看详情"
      >
        <g transform="translate(0,0) scale(1)">
          {slots.map(([x, y], index) => (
            <path
              key={index}
              d={`M${g.root[0]} ${g.root[1]} L${x} ${y}`}
              stroke={g.edgeColor}
              strokeWidth={g.edgeWidth}
            />
          ))}
          {rows.map((row, index) => {
            const [x, y] = nodes[index];
            const selected = index === 0;
            return (
              <g
                key={row[0] + index}
                data-node={row[0]}
                role="button"
                tabIndex={0}
                aria-label={"查看 " + row[0]}
                onClick={noop}
              >
                <rect
                  className={selected ? "graph-node selected" : "graph-node"}
                  x={x - g.node.width / 2}
                  y={y - g.node.height / 2}
                  width={g.node.width}
                  height={g.node.height}
                  rx={g.node.radius}
                />
                <text
                  className="graph-node-label"
                  x={x}
                  y={y - 2}
                  textAnchor="middle"
                >
                  {row[0]}
                </text>
                <text
                  className="graph-node-sub"
                  x={x}
                  y={y + 16}
                  textAnchor="middle"
                >
                  {row[1]} · {row[3] === "abnormal" ? "异常" : row[3] === "normal" ? "正常" : "未知"}
                </text>
              </g>
            );
          })}
        </g>
      </svg>
    </div>
  );
}

function ListTable() {
  return (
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
        {data.listRows.map((row) => (
          <tr key={row[0] + row[1]}>
            <td>
              <button className="link">{row[0]}</button>
            </td>
            <td>{row[1]}</td>
            <td>{row[2]}</td>
            <td>
              <Pill
                value={row[3]}
                label={row[3] === "abnormal" ? "异常" : row[3] === "normal" ? "正常" : "未知"}
              />
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Page() {
  return (
    <div className="v12-topology-page">
      <header className="v12-page-head">
        <div>
          <h1>关系拓扑</h1>
          <p>从一个资源出发查看依赖、归属与影响，不推断未经验证的因果。</p>
        </div>
        <div className="v12-actions">
          <Button>查看根资源</Button>
        </div>
      </header>
      <div className="v12-catalog-scope">
        <span>
          <i aria-hidden="true" />
          {data.clusterName}
        </span>
        <code>{data.clusterUid}</code>
        <span> / </span>
        <span>Asia/Shanghai · UTC+08:00</span>
        <span className="v12-scope-grow" />
        <span>快照 {when(data.observedAt)}</span>
      </div>
      <section className="v12-topology-card">
        <header className="v12-topology-card-head">
          <h2>关系范围</h2>
        </header>
        <div className="v12-topology-toolbar">
          <label>
            根资源{" "}
            <select aria-label="根资源" value={data.rootStableId} onChange={noop}>
              {data.rootSelect.map(([kind, name, stableId]) => (
                <option key={stableId} value={stableId}>
                  {kind} / {name}
                </option>
              ))}
            </select>
          </label>
          <label>
            关系深度{" "}
            <select aria-label="关系深度" value="2" onChange={noop}>
              <option value="1">1 层</option>
              <option value="2">2 层</option>
            </select>
          </label>
          <Button>刷新关系</Button>
          <div className="v12-topology-modes" aria-label="拓扑展示方式">
            <button className={listView ? "" : "active"} aria-pressed={!listView} onClick={noop}>
              关系图
            </button>
            <button className={listView ? "active" : ""} aria-pressed={listView} onClick={noop}>
              关系列表
            </button>
          </div>
        </div>
        <div className="v12-topology-body">
          <Space wrap className="status-note">
            <span className="v12-status" data-tone="success">
              <span aria-hidden="true">●</span>
              最新观测
            </span>
            <span>观测：{when(data.observedAt)}</span>
          </Space>
          <p className="v12-topology-summary">5 个节点 · 4 条关系 · 图版本 1/7</p>
          {listView ? <ListTable /> : <Graph />}
        </div>
      </section>
      <details className="v12-implementation">
        <summary>功能实现范围说明</summary>
        <p>{data.implementationNote}</p>
      </details>
      {drawerOpen ? (
        <Drawer
          open
          title="gateway-api-7f9c"
          width={540}
          rootClassName="v12-layer-root v12-topology-layer"
          onClose={noop}
          footer={
            <div className="v12-layer-footer">
              <Button type="primary">进入资源详情</Button>
              <Button>发起排查</Button>
            </div>
          }
        >
          <div>
            <div className="v12-topology-pills">
              <Pill value={data.drawer.health} label="异常" />
              <span className="v12-tag">{data.drawer.kind}</span>
            </div>
            <div className="v12-topology-rule" />
            <dl className="v12-key-values">
              <div>
                <dt>所属集群</dt>
                <dd>{data.clusterName}</dd>
              </div>
              <div>
                <dt>命名空间</dt>
                <dd>{data.drawer.namespace}</dd>
              </div>
              <div>
                <dt>状态摘要</dt>
                <dd>{data.drawer.summary}</dd>
              </div>
              <div>
                <dt>资源 UID</dt>
                <dd>
                  <span className="v12-mono">demo-east-1</span>
                </dd>
              </div>
              <div>
                <dt>唯一资源标识</dt>
                <dd>
                  <span className="v12-mono">{data.drawer.canonicalId}</span>
                </dd>
              </div>
              <div>
                <dt>数据来源</dt>
                <dd>{data.sourceRefs.join(" / ")}</dd>
              </div>
              <div>
                <dt>最近观测</dt>
                <dd>{when(data.observedAt)}</dd>
              </div>
            </dl>
            <div className="v12-note">
              <svg
                aria-hidden="true"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
              >
                <circle cx="12" cy="12" r="9" />
                <path d="M12 11v6M12 7h.01" />
              </svg>
              <span>资源关系表示关联与依赖，不能单独证明因果。</span>
            </div>
          </div>
        </Drawer>
      ) : null}
    </div>
  );
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <ConfigProvider locale={zhCN} theme={{ token: referenceTheme }}>
    <App>
      <PageVisualReferenceShell route="/resources/topology">
        <Page />
      </PageVisualReferenceShell>
    </App>
  </ConfigProvider>,
);
