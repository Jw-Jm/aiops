// One-shot probe: summary text codepoints and rendered text-run width on both sides.
import { chromium } from "@playwright/test";
import { createServer } from "node:http";
import { join, extname } from "node:path";
import { readFile } from "node:fs/promises";
import { installPageVisualFixture } from "./page-visual-fixture.mjs";
const dist = join(process.cwd(), "dist");
const refDist = "/tmp/ops-topology-reference-dist";
const mime = {
  ".html": "text/html",
  ".js": "application/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".svg": "image/svg+xml",
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://f");
    const p = decodeURIComponent(url.pathname);
    const base = p.startsWith("/__topology_reference/") ? refDist : dist;
    const rel = p.startsWith("/__topology_reference/")
      ? p.slice(21)
      : p.replace(/^\/+/, "");
    let f = join(base, rel || "index.html");
    let c;
    try {
      c = await readFile(f);
    } catch {
      f = join(base, "index.html");
      c = await readFile(f);
    }
    res.writeHead(200, {
      "Content-Type": mime[extname(f)] || "application/octet-stream",
    });
    res.end(c);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch({
  executablePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
  args: ["--force-color-profile=srgb", "--disable-partial-raster"],
});
const ctx = await browser.newContext({
  viewport: { width: 1440, height: 960 },
  deviceScaleFactor: 1,
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
});
async function probe(page, label) {
  const data = await page.evaluate(() => {
    let p = document.querySelector(".v12-topology-summary");
    if (!p) {
      const body = document.querySelector(".v12-topology-body") || document.querySelector(".v12-main");
      p = document.createElement("p");
      p.className = "v12-topology-summary";
      p.textContent = "5 个节点 · 4 条关系 · 图版本 1/7";
      body.appendChild(p);
    }
    const range = document.createRange();
    range.selectNodeContents(p);
    const rect = range.getBoundingClientRect();
    return {
      codes: [...(p.textContent || "")].map((c) => c.codePointAt(0).toString(16)).join(","),
      width: +rect.width.toFixed(3),
      x: +rect.x.toFixed(3),
    };
  });
  console.log(label, JSON.stringify(data));
}
const page = await ctx.newPage();
await installPageVisualFixture(page, {
  displayName: "视觉验收账号",
  clusters: [
    {
      clusterId: "c1",
      clusterUid: "prod-east",
      displayName: "华东生产集群",
      status: "active",
      revision: 3,
    },
  ],
  handler: async ({ path }) => {
    if (path === "/api/v1/resources") return { json: { data: [], meta: { nextCursor: null }, requestId: "x" } };
    if (path === "/api/v1/resources/neighbors")
      return {
        json: {
          data: {
            schemaVersion: "resource-graph/v2",
            ownerInstance: "x",
            graphRevision: { ownerEpoch: 1, graphGeneration: 7 },
            collectedAt: "2026-12-02T01:40:00Z",
            freshness: "fresh",
            partial: false,
            warnings: [],
            degradedSources: [],
            nodes: [],
            edges: [],
            budgets: { truncated: false },
            rankedEvidence: null,
            conflicts: null,
          },
          requestId: "x",
        },
      };
    return undefined;
  },
});
await page.goto(origin + "/resources/topology?clusterUid=prod-east");
await page.getByRole("heading", { name: "关系拓扑" }).waitFor();
await page.waitForTimeout(800);
await probe(page, "PRODUCT");
const ref = await ctx.newPage();
await ref.goto(origin + "/__topology_reference/?state=SL-009");
await ref.getByRole("heading", { name: "关系拓扑" }).waitFor();
await ref.waitForTimeout(800);
await probe(ref, "REFERENCE");
await browser.close();
await new Promise((r) => server.close(r));
