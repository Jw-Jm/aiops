// Smoke-renders a built reference bundle for visual self-checks.
import { chromium } from "@playwright/test";
import { createServer } from "node:http";
import { join, extname } from "node:path";
import { readFile } from "node:fs/promises";
const dist = process.argv[2];
const out = process.argv[3];
const state = process.argv[4] || "SL-009";
const mime = {
  ".html": "text/html",
  ".js": "application/javascript",
  ".css": "text/css",
  ".svg": "image/svg+xml",
  ".json": "application/json",
  ".png": "image/png",
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://f");
    const raw = decodeURIComponent(url.pathname)
      .replace(/^\/__(\w+_reference)\//, "")
      .replace(/^\/+/, "");
    let f = join(dist, raw || "index.html");
    let c;
    try { c = await readFile(f); } catch { f = join(dist, "index.html"); c = await readFile(f); }
    res.writeHead(200, { "Content-Type": mime[extname(f)] || "application/octet-stream" });
    res.end(c);
  } catch { res.writeHead(404); res.end(); }
});
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const b = await chromium.launch({
  executablePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
});
const ctx = await b.newContext({
  viewport: { width: 1440, height: 960 },
  deviceScaleFactor: 1,
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
});
const page = await ctx.newPage();
page.on("pageerror", (e) => console.log("PAGEERROR", e.message));
await page.goto("http://127.0.0.1:" + server.address().port + "/?state=" + state);
await page.waitForTimeout(1200);
await page.screenshot({ path: out });
console.log("saved", out);
await b.close();
await new Promise((r) => server.close(r));
