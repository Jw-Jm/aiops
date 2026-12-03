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
    join(root, "docs/evidence/ui-access-pixels-20261202/attempt-01"),
);
await mkdir(output, { recursive: true });
const sourceRoot = join(root, "web/tests/v12/access-security-reference");
const data = JSON.parse(await readFile(join(sourceRoot, "data.json"), "utf8"));
const original =
  "/Users/mssc/Documents/Code/ops/ui-handoff/ops-platform-v1.2-20261020";
const lock = JSON.parse(
  await readFile(join(sourceRoot, "reference-lock.json"), "utf8"),
);
const referenceFiles = Object.keys(lock.sha256).map((f) => join(sourceRoot, f));
const shellLock = JSON.parse(await readFile(join(root,"web/tests/v12/page-visual-reference/baseline.json"),"utf8"));
referenceFiles.push(...Object.keys(shellLock.sourceSHA256).map(name=>join(root,"web/tests/v12/page-visual-reference",name)));
const hashes = async () =>
  Object.fromEntries(
    await Promise.all(
      referenceFiles.map(async (f) => [
        f,
        createHash("sha256")
          .update(await readFile(f))
          .digest("hex"),
      ]),
    ),
  );
const baseline = JSON.parse(
  await readFile(join(sourceRoot, "baseline.json"), "utf8"),
);
for (const file of Object.keys(baseline.sourceHashes))
  referenceFiles.push(join(original, file));
const before = await hashes();
for (const [file, hash] of Object.entries(baseline.sourceHashes))
  assert.equal(
    before[join(original, file)],
    hash,
    "Frozen original prototype drift",
  );
for (const [file, hash] of Object.entries(lock.sha256))
  assert.equal(before[join(sourceRoot, file)], hash, "reference lock drift");
const shellRoot = join(root, "web/tests/v12/page-visual-reference");
for (const [file, hash] of Object.entries(shellLock.sourceSHA256))
  assert.equal(
    before[join(shellRoot, file)],
    hash,
    "Shared reference lock drift",
  );
const mime = {
  ".html": "text/html",
  ".js": "application/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".svg": "image/svg+xml",
};
const server = createServer(async (req, res) => {
  try {
    const url = new URL(req.url, "http://fixture"),
      path = decodeURIComponent(url.pathname);
    const base = path.startsWith("/__access_reference")
      ? "/tmp/ops-access-security-reference-dist"
      : path.startsWith("/__original")
        ? original
        : join(root, "web/dist");
    const relative = path
      .replace(/^\/__(access_reference|original)/, "")
      .replace(/^\/+/, "");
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
const report = {
  baselineVersion: "access-security-visual-baseline/1.0.7",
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
    compositor:
      ".v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask{will-change:transform}",
    stability:
      "first pair of byte-identical consecutive same-side screenshots, bounded at 6; preserves every unsettled frame; never compares sides during sampling",
  },
};
async function capture(page, file) {
  console.log("capture:start", file);
  await page.bringToFront();
  // Identical, previously qualified compositor/focus conditions on both sides;
  // no geometry, color, screenshots, masks or tolerances are transformed.
  await page.evaluate(() => {
    if (!document.getElementById("pixel-capture-compositor")) {
      const style = document.createElement("style");
      style.id = "pixel-capture-compositor";
      style.textContent =
        ".v12-main,.ant-modal,.ant-modal-container,.ant-modal-mask{will-change:transform}";
      document.head.append(style);
    }
  });
  await page.waitForTimeout(300);
  await page.mouse.move(0, 0);
  await page.evaluate(async () => {
    await document.fonts.ready;
    // Screenshot fast-forwards finite animations; a cancelled/background transition
    // may retain an unresolved finished promise, so do not await it without a bound.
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
  console.log("capture:done", file);
}
async function sourceFill(page, valid = true) {
  await page
    .getByLabel("来源标识", { exact: true })
    .fill(valid ? "visual-source" : "bad*value");
  if (valid) {
    for (const [label, value] of [
      ["后端稳定标识", "visual-backend"],
      ["凭据引用", "openbao://visual/new-source"],
      ["命名空间（逗号分隔）", "commerce"],
    ])
      await page.getByLabel(label, { exact: true }).fill(value);
  } else await page.getByLabel("后端稳定标识", { exact: true }).focus();
}
const ids = [
  "SL-019",
  "SL-020",
  "SL-104",
  "SL-168",
  "SL-169",
  "SL-170",
  "SL-171",
  "SL-172",
  "SL-364",
  "SL-365",
  "SL-366",
];
try {
  for (const id of ids) {
    const page = await context.newPage(),
      reference = await context.newPage(),
      originalPage = await context.newPage();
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
    const mock = await installPageVisualFixture(page, {
      displayName: "视觉验收账号",
      clusters: [data.cluster],
      handler: async ({ method, path }) => {
        if (method === "GET" && path === "/api/v1/admin/source-registrations")
          return {
            json: {
              data: data.sources,
              meta: { nextCursor: null },
              requestId: "access-visual-fixture",
            },
          };
      },
    });
    const clusterPage = [
      "SL-019",
      "SL-104",
      "SL-168",
      "SL-169",
      "SL-364",
    ].includes(id);
    await page.goto(
      origin +
        (clusterPage ? "/access/clusters" : "/access/sources") +
        "?clusterUid=prod-east&configClusterUid=prod-east",
    );
    await page
      .getByRole("button", {
        name: clusterPage ? "添加集群" : "添加数据来源",
        exact: true,
      })
      .waitFor();
    await page.waitForTimeout(200);
    if (id === "SL-104") {
      await page.getByLabel("搜索集群", { exact: true }).fill("没有匹配");
      await page.getByRole("button", { name: /^筛\s*选$/ }).click();
      await page.getByText("没有匹配的集群").waitFor();
    }
    if (["SL-168", "SL-364"].includes(id)) {
      await page.getByRole("button", { name: "添加集群", exact: true }).click();
      if (id === "SL-364") {
        await page.getByLabel("集群 UID", { exact: true }).fill("bad value");
        await page.getByLabel("显示名称", { exact: true }).focus();
        await page
          .getByRole("alert")
          .filter({ hasText: "请填写集群" })
          .waitFor();
      }
    }
    if (id === "SL-169") {
      await page
        .getByRole("link", { name: "添加数据来源", exact: true })
        .first()
        .click();
      await sourceFill(page);
    }
    if (["SL-170", "SL-365"].includes(id)) {
      await page
        .getByRole("button", { name: "添加数据来源", exact: true })
        .click();
      await sourceFill(page, id !== "SL-365");
    }
    if (id === "SL-171")
      await page
        .getByRole("button", { name: "检查连接", exact: true })
        .first()
        .click();
    if (["SL-172", "SL-366"].includes(id)) {
      const row = page
        .getByRole("row")
        .filter({ hasText: "victoriametrics-east" });
      await row.getByRole("button", { name: "编辑连接", exact: true }).click();
      if (id === "SL-172") {
        await page.getByLabel("来源用户名", { exact: true }).fill("reader");
        await page
          .getByLabel("来源密码", { exact: true })
          .fill("visual-password");
      } else {
        await page
          .getByLabel("来源 HTTPS 地址", { exact: true })
          .fill("http://invalid");
        await page.getByLabel("来源 CA 证书", { exact: true }).focus();
      }
    }
    await reference.goto(origin + "/__access_reference/?state=" + id);
    await reference
      .getByRole("heading", {
        name:
          id === "SL-019" ||
          id === "SL-104" ||
          id === "SL-168" ||
          id === "SL-364"
            ? "集群接入"
            : "数据来源",
        exact: true,
      })
      .waitFor();
    const product = id + "-product.png",
      expected = id + "-reference.png";
    await capture(page, product);
    await capture(reference, expected);
    const supplements = [];
    const dimensions = async (side) =>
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
    const scrollDimensions = {
      product: await dimensions(page),
      reference: await dimensions(reference),
    };
    const geometry = async (side) =>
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
    const controlGeometry = {
      product: await geometry(page),
      reference: await geometry(reference),
    };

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
    }
    await originalPage.goto(
      origin + "/__original/slices/" + id + "/index.html",
    );
    await capture(originalPage, id + "-original.png");
    report.originalDiagnostics.push({
      id,
      product,
      reference: id + "-original.png",
    });
    if (id === "SL-020") {
      console.log("negative:foreground");
      await page.bringToFront();
      console.log("negative:repeat");
      const again = await page.screenshot({ animations: "disabled" }),
        first = await readFile(join(output, product));
      assert.ok(again.equals(first), "Product capture unstable");
      report.repeatCaptureIdentical = true;
      const tag = await page.addStyleTag({
        content:
          ".v12-source-table-card .v12-surface-head h2{color:#ff0000!important}",
      });
      await capture(page, "negative-product.png");
      await tag.evaluate((n) => n.remove());
      await capture(reference, "negative-reference.png");
      report.negativeChecks.push({
        name: "product-only-card-title-color",
        product: "negative-product.png",
        reference: "negative-reference.png",
        goldenReference: expected,
      });
    }
    if (["SL-168", "SL-171"].includes(id)) {
      await page.bringToFront();
      const layer = page.locator(
        id === "SL-168" ? ".ant-modal" : ".ant-drawer",
      );
      const close = page.locator(
        id === "SL-168" ? ".ant-modal-close" : ".ant-drawer-close",
      );
      await close.focus();
      await page.keyboard.press("Tab");
      const tabContained = await layer.evaluate((node) =>
        node.contains(document.activeElement),
      );
      assert.ok(tabContained, "Tab left the open layer");
      await page.keyboard.press("Shift+Tab");
      await close.focus();
      const focus = await close.evaluate((node) => ({
        visible: node.matches(":focus-visible"),
        outline: getComputedStyle(node).outlineStyle,
        width: getComputedStyle(node).outlineWidth,
      }));
      assert.ok(
        focus.visible &&
          focus.outline !== "none" &&
          parseFloat(focus.width) > 0,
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
} finally {
  report.referenceIntegrity.after = await hashes();
  await writeFile(
    join(output, "pixel-captures.json"),
    JSON.stringify(report, null, 2) + "\n",
  );
  await browser.close();
  await new Promise((r) => server.close(r));
}
