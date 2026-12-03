// Original prototype diagnostics for batch 2 design study.
// Captures the frozen demo slices only; never used as the acceptance expectation.
import { chromium } from "@playwright/test";
import { mkdir, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { join, resolve, extname } from "node:path";

const root = resolve(new URL("../../..", import.meta.url).pathname);
const original =
  "/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020";
const ids = process.argv.slice(2);
const output = join(
  root,
  "docs/evidence/ui-1to1-20261203/original-diagnosis",
);
await mkdir(output, { recursive: true });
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
    let file = join(original, decodeURIComponent(url.pathname).replace(/^\/+/, ""));
    if (!resolve(file).startsWith(resolve(original) + "/")) throw Error("path");
    const content = await readFile2(file);
    res.writeHead(200, {
      "Content-Type": mime[extname(file)] || "application/octet-stream",
    });
    res.end(content);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
import { readFile as readFile2 } from "node:fs/promises";
await new Promise((r) => server.listen(0, "127.0.0.1", r));
const origin = "http://127.0.0.1:" + server.address().port;
const browser = await chromium.launch({
  executablePath:
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
  args: ["--force-color-profile=srgb", "--disable-partial-raster"],
});
const context = await browser.newContext({
  viewport: { width: 1440, height: 960 },
  deviceScaleFactor: 1,
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
  colorScheme: "light",
});
for (const id of ids) {
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(origin + "/slices/" + id + "/index.html");
  try {
    await page.waitForSelector("html[data-slice-ready='true']", {
      timeout: 10000,
    });
  } catch {
    errors.push("sliceReady timeout");
  }
  await page.waitForTimeout(600);
  await page.screenshot({
    path: join(output, id + "-original.png"),
    animations: "disabled",
  });
  const err = await page.evaluate(() =>
    document.documentElement.dataset.sliceError,
  );
  if (err) errors.push("sliceError: " + err);
  console.log(id, errors.length ? "ERRORS: " + errors.join(" | ") : "ok");
  await page.close();
}
await browser.close();
await new Promise((r) => server.close(r));
