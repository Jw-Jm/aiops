import {findingRow as declaredFindingRow} from "./overview-security-reference/finding-data.mjs";
// Batch-2 page pixel driver: production router + explicit visual protocol
// fixture vs independently authored static references. Not a login, live
// source or API acceptance environment; unknown endpoints fail closed.
import { pageVisualFixture as catalogData } from "./page-visual-data.mjs";
import { chromium } from "@playwright/test";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { join, resolve, extname } from "node:path";
import { createHash } from "node:crypto";
import assert from "node:assert/strict";
import {
  installPageVisualFixture,
  settlePageVisual,
} from "./page-visual-fixture.mjs";

const root = resolve(new URL("../../..", import.meta.url).pathname);
const output = resolve(
  process.argv[2] ||
    join(root, "docs/evidence/ui-1to1-20261203/attempt-01"),
);
const statesArg = process.env.OPS_BATCH2_STATES;
const ALL = {
  SL009: ["SL-009", "topology"],
  SL126: ["SL-126", "topology"],
  SL127: ["SL-127", "topology"],
  SL006: ["SL-006", "overview"],
  SL097: ["SL-097", "overview"],
  SL119: ["SL-119", "overview"],
  SL120: ["SL-120", "overview"],
  SL337: ["SL-337", "overview"],
  SL338: ["SL-338", "overview"],
  SL339: ["SL-339", "overview"],
  SL003: ["SL-003", "overview"],
  SL004: ["SL-004", "overview"],
  SL118: ["SL-118", "overview"],
};
for (const id of ["SL-008","SL-043","SL-096","SL-098","SL-125","SL-298","SL-328","SL-433"]) ALL[id.replace("-","")]=[id,"resources"];
const order = statesArg
  ? statesArg.split(",")
  : Object.keys(ALL);
await mkdir(output, { recursive: true });
const original =
  "/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020";
const data = JSON.parse(
  await readFile(
    join(root, "web/tests/v12/topology-security-reference/data.json"),
    "utf8",
  ),
);
const lock = JSON.parse(
  await readFile(
    join(root, "web/tests/v12/topology-security-reference/reference-lock.json"),
    "utf8",
  ),
);
const shellLock = JSON.parse(
  await readFile(
    join(root, "web/tests/v12/page-visual-reference/baseline.json"),
    "utf8",
  ),
);
const referenceFiles = Object.keys(lock.sha256).map((f) =>
  join(root, "web/tests/v12/topology-security-reference", f),
);
referenceFiles.push(
  ...Object.keys(shellLock.sourceSHA256).map(name=>join(root,"web/tests/v12/page-visual-reference",name)),
);
const hashes = async () =>
  Object.fromEntries(
    await Promise.all(
      referenceFiles.map(async (f) => [
        f,
        createHash("sha256").update(await readFile(f)).digest("hex"),
      ]),
    ),
  );
const baseline = JSON.parse(
  await readFile(
    join(root, "web/tests/v12/topology-security-reference/baseline.json"),
    "utf8",
  ),
);
const overviewDir = join(root, "web/tests/v12/overview-security-reference");
const overviewLock = JSON.parse(await readFile(join(overviewDir, "reference-lock.json"), "utf8"));
const overviewBaseline = JSON.parse(await readFile(join(overviewDir, "baseline.json"), "utf8"));
for (const [file, hash] of Object.entries(overviewLock.sha256))
  referenceFiles.push(join(overviewDir, file));
for (const file of Object.keys(overviewBaseline.sourceHashes))
  referenceFiles.push(join(original, file));
const overviewData = JSON.parse(await readFile(join(overviewDir, "data.json"), "utf8"));
for (const file of Object.keys(baseline.sourceHashes))
  referenceFiles.push(join(original, file));
const resourceDir=join(root,"web/tests/v12/resources-security-reference");
const resourceLock=JSON.parse(await readFile(join(resourceDir,"reference-lock.json"),"utf8"));
const resourceBaseline=JSON.parse(await readFile(join(resourceDir,"baseline.json"),"utf8"));
for(const name of Object.keys(resourceLock.sha256))referenceFiles.push(join(resourceDir,name));
for(const name of Object.keys(resourceBaseline.originalSourceSHA256))referenceFiles.push(join(original,name));
referenceFiles.push(join(root,"web/tests/v12/page-visual-data.mjs"),join(root,"web/tests/v12/ownership-security-reference/fixture.ts"),join(root,"web/tests/v12/ownership-security-reference/catalog.css"));
const before = await hashes();
for (const [file, hash] of Object.entries(baseline.sourceHashes))
  assert.equal(before[join(original, file)], hash, "Frozen original drift");
for (const [file, hash] of Object.entries(lock.sha256))
  assert.equal(before[join(root, "web/tests/v12/topology-security-reference", file)], hash, "reference lock drift");
for (const [file, hash] of Object.entries(shellLock.sourceSHA256))
  assert.equal(
    before[join(root, "web/tests/v12/page-visual-reference", file)],
    hash,
    "Shared shell lock drift",
  );

for(const [name,hash] of Object.entries(resourceLock.sha256))assert.equal(before[join(resourceDir,name)],hash,"resource reference drift");
const productDist = join(root, "web/dist");
const referenceDists = {
  topology: "/tmp/ops-topology-reference-dist",
  overview: "/tmp/ops-overview-reference-dist",
  resources: "/tmp/ops-resources-reference-dist",
};
const mime = {
  ".html": "text/html",
  ".js": "application/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".svg": "image/svg+xml",
  ".png": "image/png",
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://fixture");
    const path = decodeURIComponent(url.pathname);
    let base = productDist;
    let relative = path.replace(/^\/+/, "");
    if (path.startsWith("/__topology_reference/")) {
      base = referenceDists.topology;
      relative = path.slice("/__topology_reference/".length);
    } else if (path.startsWith("/__overview_reference/")) {
      base = referenceDists.overview;
      relative = path.slice("/__overview_reference/".length);
    } else if (path.startsWith("/__resources_reference/")) {
      base=referenceDists.resources;relative=path.slice("/__resources_reference/".length);
    } else if (path.startsWith("/__original/")) {
      base = original;
      relative = path.slice("/__original/".length);
    }
    let file = join(base, relative || "index.html");
    if (!resolve(file).startsWith(resolve(base) + "/")) throw Error("path");
    let content;
    try {
      content = await readFile(file);
    } catch {
      file = join(base, "index.html");
      content = await readFile(file);
    }
    res.writeHead(200, {
      "Content-Type": mime[extname(file)] || "application/octet-stream",
    });
    res.end(content);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch({
  executablePath:
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
  args: [
    "--force-color-profile=srgb",
    "--disable-gpu",
    "--disable-partial-raster",
    "--run-all-compositor-stages-before-draw",
    "--num-raster-threads=1",
    "--disable-threaded-scrolling",
  ],
});
const context = await browser.newContext({
  viewport: { width: 1440, height: 960 },
  deviceScaleFactor: 1,
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
  colorScheme: "light",
});
context.setDefaultTimeout(8000);
const FAMILY_BASELINE = {
  topology: "topology-security-visual-baseline/1.0.0",
  overview: "overview-security-visual-baseline/"+overviewBaseline.version,
  resources:"resources-security-visual-baseline/"+resourceBaseline.version,
};
const report = {
  baselineVersion: FAMILY_BASELINE,
  scope:
    "production router + declared visual protocol fixture; not actual login/API/live source acceptance",
  states: [],
  originalDiagnostics: [],
  repeatCaptureIdentical: false,
  negativeChecks: [],
  referenceIntegrity: { before, after: {} },
  requests: [],
  errors: [],
  keyboardChecks: [],
  stabilityChecks: [],
  captureProtocol: {
    browser: browser.version(),
    viewport: [1440, 960],
    deviceScaleFactor: 1,
    locale: "zh-CN",
    timezone: "Asia/Shanghai",
    pointer: [0, 0],
    focus:
      "blur activeElement after settling; keyboard behavior checked separately",
    args: [
      "--force-color-profile=srgb",
    "--disable-gpu",
      "--disable-partial-raster",
      "--run-all-compositor-stages-before-draw",
      "--num-raster-threads=1",
      "--disable-threaded-scrolling",
    ],
    viewportPreparation:"both sides scroll document to bottom then return all containers to zero before main capture",
    compositor:
      ".v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask,.ant-drawer-content,.ant-drawer .ant-btn,.ant-drawer .v12-note{will-change:transform}",
    stability:
      "first pair of byte-identical consecutive same-side screenshots, bounded at 6; preserves every unsettled frame; never compares sides during sampling",
  },
};
async function capture(page, file) {
  await page.bringToFront();
  await page.evaluate(() => {
    if (!document.getElementById("pixel-capture-compositor")) {
      const style = document.createElement("style");
      style.id = "pixel-capture-compositor";
      style.textContent =
        ".v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask,.ant-drawer-content,.ant-drawer .ant-btn,.ant-drawer .v12-note{will-change:transform}";
      document.head.append(style);
    }
  });
  await page.waitForTimeout(300);
  await page.mouse.move(0, 0);
  await page.evaluate(async () => {
    await document.fonts.ready;
    await Promise.race([
      Promise.all(
        document
          .getAnimations()
          .filter(
            (a) =>
              a.playState === "running" &&
              Number.isFinite(a.effect?.getComputedTiming().endTime),
          )
          .map((a) => a.finished.catch(() => {})),
      ),
      new Promise((resolve) => setTimeout(resolve, 1000)),
    ]);
    document.activeElement?.blur?.();
  });
  let previous = await page.screenshot({ animations: "disabled" });
  let stable = false;
  for (let attempt = 1; attempt <= 6; attempt++) {
    await page.waitForTimeout(100);
    const current = await page.screenshot({ animations: "disabled" });
    if (previous.equals(current)) {
      await writeFile(join(output, file), current);
      stable = true;
      report.stabilityChecks.push({
        file,
        attempts: attempt,
        consecutiveBytesIdentical: true,
      });
      break;
    }
    await writeFile(
      join(output, file.replace(".png", "-unsettled-" + attempt + ".png")),
      previous,
    );
    previous = current;
  }
  assert.ok(stable, "State did not settle before capture: " + file);
}
const tenant = "11111111-1111-4111-8111-111111111111";
const clusterUid = "prod-east";
const sourceId = "019a0000-0000-7000-8000-0000000000b1";
const observedAt = data.observedAt;
const entity = ([kind, name, stableId, namespace], health, summary) => ({
  canonicalId: `k8s+v1://${tenant}/${clusterUid}/core/${kind}/${stableId}`,
  tenantId: tenant,
  domain: "k8s",
  scope: clusterUid,
  apiGroup: "core",
  kind,
  stableId,
  name,
  namespace: namespace || null,
  labels: {},
  attributes: { health, ...(summary ? { summary } : {}) },
  sourceRefs: data.sourceRefs,
  firstObservedAt: "2026-12-02T01:00:00Z",
  lastObservedAt: observedAt,
});
const resources = data.rootSelect.map((row, index) =>
  entity(
    row,
    row[1] === data.rootSelect[0][1] && index === 0
      ? "abnormal"
      : ["demo-east-1", "demo-east-4", "demo-east-8"].includes(row[2])
        ? "abnormal"
        : ["demo-east-5", "demo-east-15"].includes(row[2])
          ? "unknown"
          : "normal",
    row[2] === "demo-east-1" ? data.drawer.summary : undefined,
  ),
);
const byStable = (id) => resources.find((node) => node.stableId === id);
const rootEntity = byStable(data.rootStableId);
const neighborIds = ["demo-east-4", "demo-east-7", "demo-east-5", "demo-east-14"];
const neighbors = neighborIds.map(byStable);
const edgeKinds = ["owned_by", "scheduled_on", "selected_by", "discovered_as"];
const graph = {
  schemaVersion: "resource-graph/v2",
  ownerInstance: "visual-fixture",
  graphRevision: { ownerEpoch: 1, graphGeneration: 7 },
  collectedAt: observedAt,
  freshness: "fresh",
  partial: false,
  warnings: [],
  degradedSources: [],
  nodes: [rootEntity, ...neighbors],
  edges: neighbors.map((node, index) => ({
    from: rootEntity.canonicalId,
    to: node.canonicalId,
    kind: edgeKinds[index],
    provenance: {
      sourceRegistrationId: sourceId,
      ruleVersion: "visual-fixture/v1",
      observedAt,
    },
    confidence: 1,
    observedAt,
    validFrom: observedAt,
    ttl: 0,
  })),
  budgets: {
    maxDepth: 2,
    storageMaxDepth: 2,
    maxNodes: 200,
    maxEdges: 400,
    nodeCount: 5,
    edgeCount: 4,
    truncated: false,
  },
  rankedEvidence: null,
  conflicts: null,
  observationSources: [
    { sourceRegistrationId: sourceId, revision: 3, scopeDigest: "sha256:" + "a".repeat(64) },
  ],
};
const envelope = (payload) => ({ data: payload, requestId: "visual-protocol-fixture" });
async function topologyFixture(page) {
  return installPageVisualFixture(page, {
    displayName: "视觉验收账号",
    clusters: [
      {
        clusterId: "019a0000-0000-7000-8000-0000000000c1",
        clusterUid,
        displayName: data.clusterName,
        status: "active",
        revision: 3,
      },
    ],
    handler: async ({ method, path }) => {
      if (method !== "GET")
        return {
          status: 501,
          json: {
            error: {
              code: "VISUAL_WRITE_FORBIDDEN",
              message: "No writes accepted in pixel fixture",
              retryable: false,
            },
            requestId: "visual-protocol-fixture",
          },
        };
      if (path === "/api/v1/resources")
        return {
          json: {
            ...envelope(resources),
            meta: {
              nextCursor: null,
              freshness: "fresh",
              collectedAt: observedAt,
              partial: false,
              warnings: [],
              degradedSources: [],
              graphRevision: { ownerEpoch: 1, graphGeneration: 7 },
              summary: {
                total: resources.length,
                filterOptions: {
                  kinds: [...new Set(resources.map((node) => node.kind))],
                  namespaces: [...new Set(resources.map((node) => node.namespace).filter(Boolean))],
                  clusterScoped: true,
                },
              },
            },
          },
        };
      if (path === "/api/v1/resources/neighbors")
        return { json: { ...envelope(graph), meta: { nextCursor: null } } };
      if (path === "/api/v1/resources/by-canonical-id")
        return { json: envelope({ nodes: graph.nodes, edges: graph.edges }) };
      return undefined;
    },
  });
}
const tenantId = overviewData.tenantId;
const clusterEnvelope = (c) => ({
  clusterId: "019a0000-0000-7000-8000-0000000000" + (c.clusterUid === "prod-east" ? "c1" : "c2"),
  clusterUid: c.clusterUid,
  displayName: c.displayName,
  status: "active",
  revision: 3,
});

const findingRow=(row)=>declaredFindingRow(row,tenantId);
const overviewEnvelope = (clusterUid) => {
  const entry = overviewData.overview[clusterUid];
  return {
    data: {
      counts: entry.counts,
      observedAt: entry.observedAt,
      priorityIncidents: entry.priorityIncidents.map((incident) => ({
        incidentId: incident.incidentId,
        title: incident.title,
        severity: incident.severity,
        state: incident.state,
        rcaStatus: incident.rcaStatus,
        startedAt: incident.startedAt,
        resourceName: incident.resourceName,
      })),
      resourceObservation: {
        freshness: "fresh",
        collectedAt: entry.observedAt,
        partial: false,
        warnings: [],
        degradedSources: [],
      },
      resourceError: null,
    },
    requestId: "visual-protocol-fixture",
  };
};
async function overviewFixture(page) {
  return installPageVisualFixture(page, {
    displayName: overviewData.displayName,
    clusters: overviewData.clusters.map(clusterEnvelope),
    handler: async ({ method, path, url }) => {
      if (method !== "GET")
        return {
          status: 501,
          json: {
            error: {
              code: "VISUAL_WRITE_FORBIDDEN",
              message: "No writes accepted in pixel fixture",
              retryable: false,
            },
            requestId: "visual-protocol-fixture",
          },
        };
      if (path === "/api/v1/overview") {
        const clusterUid = new URL(url).searchParams.get("clusterUid");
        return { json: overviewEnvelope(clusterUid) };
      }
      if (path === "/api/v1/findings") {
        const clusterUid = new URL(url).searchParams.get("clusterUid") || "prod-east";
        return {
          json: {
            data: (overviewData.findings[clusterUid] || []).map(findingRow),
            requestId: "visual-protocol-fixture",
            meta: {
              nextCursor: null,
              freshness: "fresh",
              collectedAt: overviewData.observedAt,
              partial: false,
              warnings: [],
              degradedSources: [],
            },
          },
        };
      }
      if (path === "/api/v1/incidents")
        return {
          json: {
            data: overviewData.linkIncidents.map((incident) => ({
              incidentId: incident.incidentId,
              revision: incident.revision,
              state: "open",
            })),
            requestId: "visual-protocol-fixture",
            meta: { nextCursor: null },
          },
        };
      const incidentMatch = /^\/api\/v1\/incidents\/([0-9a-f-]+)$/.exec(path);
      if (incidentMatch) {
        const incident =
          overviewData.linkIncidents.find((row) => row.incidentId === incidentMatch[1]) ||
          overviewData.overview["prod-east"].priorityIncidents.find(
            (row) => row.incidentId === incidentMatch[1],
          ) ||
          overviewData.overview["staging-north"].priorityIncidents.find(
            (row) => row.incidentId === incidentMatch[1],
          );
        return {
          json: {
            data: incident
              ? {
                  incidentId: incident.incidentId,
                  revision: incident.revision ?? 1,
                  state: "open",
                }
              : { incidentId: incidentMatch[1], revision: 1, state: "open" },
            requestId: "visual-protocol-fixture",
          },
        };
      }
      return undefined;
    },
  });
}
const deniedResource=(id)=>["SL-096","SL-328","SL-433"].includes(id);
async function resourcesFixture(page,id){return installPageVisualFixture(page,{
 roles:deniedResource(id)?["platform_admin"]:["operator","platform_admin"],
 handler:({method,path,url})=>{
  if(method!=="GET")return undefined;
  if(path==="/api/v1/resources"){
   let rows=[catalogData.root,...catalogData.neighbors];
   const ids=url.searchParams.getAll("canonicalIds").flatMap(x=>x.split(","));
   if(ids.length)rows=rows.filter(n=>ids.includes(n.canonicalId));
   if(url.searchParams.get("q"))rows=rows.filter(n=>n.name.includes(url.searchParams.get("q")));
   if(url.searchParams.get("health"))rows=rows.filter(n=>n.attributes.health===url.searchParams.get("health"));
   return {json:{...envelope(rows),meta:{nextCursor:null,freshness:"fresh",collectedAt:catalogData.identity.observedAt,partial:false,warnings:[],degradedSources:[],summary:{total:rows.length,filterOptions:{kinds:["Pod","Deployment","Node","Service","EndpointSlice"],namespaces:["commerce"],clusterScoped:true}}}}};
  }
  if(path==="/api/v1/resources/by-canonical-id")return {json:envelope(catalogData.graph)};
 }
})}
const FAMILY = {
 resources:{fixture:resourcesFixture,referencePrefix:"/__resources_reference/",route:(id)=>(deniedResource(id)?"/resources":"/resources?clusterUid=prod-east")+(id==="SL-298"?"&health=abnormal&assistantQueryResultId=019b0000-0000-7000-8000-000000000701&aiFrom=assistant&aiDataset=resources&aiCount=1&aiSnapshotAt=2026-12-02T01%3A40%3A00Z&aiScopeDigest=sha256%3Avisual":""),ready:(page,id)=>page.getByRole("heading",{name:deniedResource(id)?"访问范围受限":"资源目录",exact:true}).waitFor()},
  topology: {
    fixture: topologyFixture,
    referencePrefix: "/__topology_reference/",
    route: "/resources/topology?clusterUid=prod-east",
    ready: (page) =>
      page.getByRole("heading", { name: "关系拓扑", exact: true }).waitFor(),
  },
  overview: {
    fixture: overviewFixture,
    referencePrefix: "/__overview_reference/",
    route: "/overview?clusterUid=prod-east",
    ready: (page) =>
      page.getByRole("heading", { name: "运行总览", exact: true }).waitFor(),
  },
};
async function reach(id, family, page) {
  if(family==="resources"){
    if(id==="SL-043"){
      for(const node of [catalogData.root,catalogData.neighbors[0]])await page.getByRole("checkbox",{name:"选择 "+node.name+" · "+node.kind+" · "+(node.namespace||"集群级资源"),exact:true}).check();
      await page.getByRole("button",{name:"对比资源",exact:true}).click();
      await page.getByRole("dialog",{name:"资源对比"}).waitFor();
    }
    if(id==="SL-098"){
      await page.getByLabel("搜索资源",{exact:true}).fill("没有匹配");
      await page.getByRole("button",{name:/^筛\s*选$/}).click();
      await page.getByText("当前筛选范围没有正式数据",{exact:true}).waitFor();
    }
    if(id==="SL-125"){
      await page.getByRole("button",{name:"速览",exact:true}).first().click();
      await page.getByRole("button",{name:"发起排查",exact:true}).waitFor();
    }
    if(id==="SL-328"||id==="SL-433"){
      await page.getByRole("button",{name:"查看当前身份",exact:true}).click();
      await page.getByText("可操作集群",{exact:true}).waitFor();
      if(id==="SL-433")await page.getByRole("button",{name:"修改密码",exact:true}).click();
    }
  }
  if (id === "SL-097") {
    await page
      .getByRole("button", { name: "切换运行集群", exact: true })
      .click();
    await page.getByLabel("运行集群", { exact: true }).click();
    await page.getByText("华北预发布集群 · staging-north", { exact: true }).click();
    await page.getByRole("button", { name: "应用范围", exact: true }).click();
    await page
      .getByRole("heading", { name: "运行总览", exact: true })
      .waitFor();
    await page
      .getByText("华北预发布集群", { exact: true })
      .first()
      .waitFor();
  }
  if (id === "SL-119") {
    await page.getByRole("button", { name: "授权集群汇总", exact: true }).click();
    await page.getByText("汇总仅包含当前身份授权范围").waitFor();
  }
  if (id === "SL-120" || id === "SL-337" || id === "SL-338" || id === "SL-339") {
    const row = page.getByRole("button", { name: "详情", exact: true }).first();
    await row.click();
    await page.getByText("状态时间线").waitFor();
    if (id === "SL-337") await page.getByRole("tab", { name: "状态时间线" }).click();
    if (id === "SL-338") await page.getByRole("tab", { name: "原始数据" }).click();
    if (id === "SL-339")
      await page.getByRole("button", { name: "关联 / 纠正故障", exact: true }).click();
  }
  if (id === "SL-003" || id === "SL-004" || id === "SL-118") {
    await page.getByRole("button", { name: "我的账号", exact: true }).click();
    await page.getByText("可操作集群").waitFor();
    if (id !== "SL-003") {
      await page.getByRole("button", { name: "修改密码", exact: true }).click();
      await page.getByText("仅修改当前账号密码，不扩大角色与数据权限。").waitFor();
      if (id === "SL-118") {
        await page.getByLabel("密码", { exact: true }).fill("short");
        await page.getByRole("button", { name: "保存密码", exact: true }).click();
      }
    }
  }
  if (id === "SL-126") {
    await page.getByRole("button", { name: "查看根资源", exact: true }).click();
    await page.getByText("资源关系表示关联与依赖").waitFor();
  }
  if (id === "SL-127") {
    await page.getByRole("button", { name: "关系列表", exact: true }).click();
    await page.getByRole("button", { name: rootEntity.name }).first().waitFor();
  }
}
const dimensions = (side) =>
  side.evaluate(() => {
    const nodes = [
      ...new Set(
        [
          document.scrollingElement,
          document.querySelector(".v12-main"),
          ...document.querySelectorAll(".ant-modal-body,.ant-drawer-body"),
        ].filter(Boolean),
      ),
    ];
    return nodes.map((n) => ({
      tag: n.tagName,
      className: n.className,
      clientHeight: n.clientHeight,
      scrollHeight: n.scrollHeight,
      scrollTop: n.scrollTop,
      overflow: n.scrollHeight > n.clientHeight + 1,
    }));
  });
const geometry = (side) =>
  side.evaluate(() =>
    [
      ...document.querySelectorAll(
        ".ant-modal input,.ant-modal textarea,.ant-modal .ant-select-selector,.ant-modal .ant-btn,.ant-drawer input,.ant-drawer .ant-select-selector,.ant-drawer .ant-btn",
      ),
    ]
      .filter((n) => n.getBoundingClientRect().width > 0)
      .map((n) => {
        const r = n.getBoundingClientRect(),
          s = getComputedStyle(n);
        return {
          tag: n.tagName,
          type: n.getAttribute("type"),
          x: r.x,
          y: r.y,
          width: r.width,
          height: r.height,
          radius: s.borderRadius,
          border: s.border,
          font: s.font,
          lineHeight: s.lineHeight,
          boxShadow: s.boxShadow,
          transform: s.transform,
          opacity: s.opacity,
        };
      }),
  );
let activePage;
try {
  for (const key of order) {
    const [id, familyName] = ALL[key];
    const family = FAMILY[familyName];
    const page = await context.newPage(),
      reference = await context.newPage(),
      originalPage = await context.newPage();
    activePage=page;
    page.on("pageerror", (e) => report.errors.push({ id, error: e.message }));
    reference.on("pageerror", (e) =>
      report.errors.push({ id, side: "reference", error: e.message }),
    );
    reference.on("request", (r) => {
      if (new URL(r.url()).pathname.startsWith("/api/"))
        report.errors.push({
          id,
          side: "reference",
          error: "Reference attempted product API",
        });
    });
    const mock = await family.fixture(page,id);
    await page.goto(origin + (typeof family.route==="function"?family.route(id):family.route));
    await family.ready(page,id);
    await page.waitForTimeout(200);
    await reach(id, familyName, page);
    await reference.goto(
      origin + family.referencePrefix + "?state=" + id,
    );
    await reference
      .getByRole("heading", {
        name: familyName === "overview" ? "运行总览" : familyName === "resources" ? (deniedResource(id)?"访问范围受限":"资源目录") : "关系拓扑",
        exact: true,
      })
      .waitFor();
    // Normalize fixed/sticky backdrop paint after opening a layer. Both pages
    // traverse their document once, then capture the same unscrolled viewport.
    for (const side of [page, reference]) {
      await side.bringToFront();
      await side.evaluate(()=>{document.scrollingElement.scrollTop=document.scrollingElement.scrollHeight});
      await side.waitForTimeout(60);
      await side.evaluate(() => {
        const nodes = [document.scrollingElement, document.querySelector('.v12-main'), ...document.querySelectorAll('.ant-modal-body,.ant-drawer-body')].filter(Boolean);
        nodes.forEach((node) => node.scrollTop = 0);
      });
      await side.waitForTimeout(60);
    }
    if(id==='SL-125') {
      await page.waitForTimeout(500);await reference.waitForTimeout(500);
      const inspect=side=>side.evaluate(()=>[...document.querySelectorAll('.v12-resource-quick-layer .ant-drawer-footer button,.v12-resource-quick-layer .v12-note,.v12-resource-quick-layer .v12-note svg')].map(n=>{const c=getComputedStyle(n);return {tag:n.tagName,text:n.textContent,rect:n.getBoundingClientRect().toJSON(),style:Object.fromEntries([...c].map(k=>[k,c.getPropertyValue(k)]))}}));
      await writeFile(join(output,'SL-125-style-diagnostic.json'),JSON.stringify({product:await inspect(page),reference:await inspect(reference)},null,2));
    }
    const product = id + "-product.png",
      expected = id + "-reference.png";
    await capture(page, product);
    await capture(reference, expected);
    const scrollDimensions = {
      product: await dimensions(page),
      reference: await dimensions(reference),
    };
    const controlGeometry = {
      product: await geometry(page),
      reference: await geometry(reference),
    };
    const supplements = [];
    if (
      [...scrollDimensions.product, ...scrollDimensions.reference].some(
        (n) => n.overflow,
      )
    ) {
      for (const side of [page, reference])
        await side.evaluate(() => {
          const nodes = [
            document.scrollingElement,
            document.querySelector(".v12-main"),
            ...document.querySelectorAll(".ant-modal-body,.ant-drawer-body"),
          ].filter(Boolean);
          nodes.forEach((n) => (n.scrollTop = n.scrollHeight));
        });
      const p = id + "-bottom-product.png",
        r = id + "-bottom-reference.png";
      await capture(page, p);
      await capture(reference, r);
      supplements.push({
        product: p,
        reference: r,
        controlGeometry: {
          product: await geometry(page),
          reference: await geometry(reference),
        },
        scrollDimensions: {
          product: await dimensions(page),
          reference: await dimensions(reference),
        },
      });
      // Bottom frames are captured at the scrolled position; every later check
      // and capture compares the unscrolled page.
      for (const side of [page, reference])
        await side.evaluate(() => {
          const nodes = [
            document.scrollingElement,
            document.querySelector(".v12-main"),
            ...document.querySelectorAll(".ant-modal-body,.ant-drawer-body"),
          ].filter(Boolean);
          nodes.forEach((n) => (n.scrollTop = 0));
        });
      await page.waitForTimeout(100);
    }
    await originalPage.goto(origin + "/__original/slices/" + id + "/index.html");
    await capture(originalPage, id + "-original.png");
    report.originalDiagnostics.push({
      id,
      product,
      reference: id + "-original.png",
    });
    if(report.states.length===0){
      await capture(page,"repeat-product.png");
      assert.ok((await readFile(join(output,"repeat-product.png"))).equals(await readFile(join(output,product))),"Product capture unstable");
      report.repeatCaptureIdentical=true;
      const tag=await page.addStyleTag({content:".v12-topology-card-head h2,.v12-overview-card-head h2,.v12-catalog-card-head h2{color:#ff0000!important}"});
      await capture(page,"negative-product.png");await tag.evaluate(n=>n.remove());await capture(reference,"negative-reference.png");
      report.negativeChecks.push({name:"product-only-card-title-color",product:"negative-product.png",reference:"negative-reference.png",goldenReference:expected});
    }
    if (id === "SL-126") {
      await page.bringToFront();
      const layer = page.locator(".ant-drawer");
      const close = page.locator(".ant-drawer-close");
      await close.focus();
      await page.keyboard.press("Tab");
      const tabContained = await layer.evaluate((node) =>
        node.contains(document.activeElement),
      );
      assert.ok(tabContained, "Tab left the open drawer");
      await page.keyboard.press("Shift+Tab");
      await close.focus();
      const focus = await close.evaluate((node) => ({
        visible: node.matches(":focus-visible"),
        outline: getComputedStyle(node).outlineStyle,
        width: getComputedStyle(node).outlineWidth,
      }));
      assert.ok(
        focus.visible && focus.outline !== "none" && parseFloat(focus.width) > 0,
        "Keyboard focus is invisible",
      );
      await page.screenshot({
        path: join(output, id + "-keyboard-focus.png"),
        animations: "disabled",
      });
      await page.keyboard.press("Escape");
      await layer.waitFor({ state: "hidden" });
      report.keyboardChecks.push({
        id,
        tabContained,
        focus,
        escapeClosed: true,
      });
    }
    report.states.push({
      id,
      family: familyName,
      product,
      reference: expected,
      supplements,
      scrollDimensions,
      controlGeometry,
    });
    assert.equal(
      mock.unhandled.length,
      0,
      "Unhandled visual protocol endpoint: " + id,
    );
    report.requests.push({
      id,
      unhandled: mock.unhandled,
      apiCount: mock.requests.length,
    });
    await page.close();
    await reference.close();
    await originalPage.close();
    await writeFile(
      join(output, "pixel-captures.json"),
      JSON.stringify(report, null, 2) + "\n",
    );
  }
  assert.equal(report.errors.length, 0);
} catch(error) {
  report.failure=String(error);
  if(activePage && !activePage.isClosed()){
    report.failurePage=await activePage.evaluate(()=>({url:location.href,headings:[...document.querySelectorAll('h1,h2')].map(n=>n.textContent),text:document.body.innerText.slice(-2500)}));
    await activePage.screenshot({path:join(output,'failure-page.png'),animations:'disabled'});
  }
  throw error;
} finally {
  report.referenceIntegrity.after = await hashes();
  await writeFile(
    join(output, "pixel-captures.json"),
    JSON.stringify(report, null, 2) + "\n",
  );
  await browser.close();
  await new Promise((r) => server.close(r));
}
