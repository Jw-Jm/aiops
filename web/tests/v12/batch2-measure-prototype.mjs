// Measures the frozen prototype's rendered geometry for reference design work.
// The prototype is the declared design authority; the product is never measured
// to build the expectation.
import { chromium } from "@playwright/test";
import { createServer } from "node:http";
import { join, resolve, extname } from "node:path";
import { readFile } from "node:fs/promises";

const original =
  "/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020";
const id = process.argv[2];
const selector = process.argv[3] || "[data-slice-surface='main'],main";
const mime = {
  ".html": "text/html",
  ".js": "application/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".svg": "image/svg+xml",
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://fixture");
    let file = join(
      original,
      decodeURIComponent(url.pathname).replace(/^\/+/, ""),
    );
    if (!resolve(file).startsWith(resolve(original) + "/")) throw Error("path");
    const content = await readFile(file);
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
  executablePath: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
  args: ["--force-color-profile=srgb", "--disable-partial-raster"],
});
const context = await browser.newContext({
  viewport: { width: 1440, height: 960 },
  deviceScaleFactor: 1,
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
});
const page = await context.newPage();
await page.goto(origin + "/slices/" + id + "/index.html");
await page.waitForSelector("html[data-slice-ready='true']", { timeout: 10000 });
await page.waitForTimeout(500);
const data = await page.evaluate((selector) => {
  const out = [];
  for (const node of document.querySelectorAll(selector)) {
    const r = node.getBoundingClientRect();
    const s = getComputedStyle(node);
    out.push({
      sel:
        node.tagName.toLowerCase() +
        (node.id ? "#" + node.id : "") +
        (node.className && typeof node.className === "string"
          ? "." + node.className.trim().replace(/\s+/g, ".")
          : ""),
      text: (node.textContent || "").trim().slice(0, 40),
      x: +(r.x + window.scrollX).toFixed(1),
      y: +(r.y + window.scrollY).toFixed(1),
      w: +r.width.toFixed(1),
      h: +r.height.toFixed(1),
      font: s.font,
      color: s.color,
      background: s.backgroundColor,
      border: s.border,
      radius: s.borderRadius,
      padding: s.padding,
      margin: s.margin,
      display: s.display,
      gap: s.gap,
    });
  }
  return out;
}, selector);
console.log(JSON.stringify(data, null, 1));
await browser.close();
await new Promise((r) => server.close(r));
