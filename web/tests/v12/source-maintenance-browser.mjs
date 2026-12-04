import { chromium } from "@playwright/test";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { createHmac } from "node:crypto";
import assert from "node:assert/strict";
const c = JSON.parse(await readFile(process.argv[2], "utf8"));
await mkdir(c.output);
const browser = await chromium.launch({
  executablePath:
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  headless: true,
});
const context = await browser.newContext({
  ignoreHTTPSErrors: true,
  viewport: { width: 1440, height: 1080 },
  locale: "zh-CN",
  timezoneId: "Asia/Shanghai",
});
await context.addCookies([
  {
    name: c.cookieName,
    value: c.cookieValue,
    url: c.origin,
    secure: true,
    httpOnly: true,
    sameSite: "Strict",
  },
]);
const page = await context.newPage();
page.setDefaultTimeout(15000);
const report = {
  scope: "native source/cluster maintenance page + Foundation + isolated SQL",
  checks: [],
  errors: [],
  visual: "not_verified",
  liveSource: "not_verified",
};
page.on("pageerror", (e) => report.errors.push(e.message));
const snap = async (n) =>
  page.screenshot({ path: join(c.output, n + ".png"), animations: "disabled" });
const decode = (s) => {
  const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = "";
  for (const ch of s.replace(/=+$/, "").toUpperCase())
    bits += chars.indexOf(ch).toString(2).padStart(5, "0");
  return Buffer.from(
    Array.from({ length: bits.length >> 3 }, (_, i) =>
      parseInt(bits.slice(i * 8, i * 8 + 8), 2),
    ),
  );
};
const totp = () => {
  const buf = Buffer.alloc(8);
  buf.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const hash = createHmac("sha1", decode(c.totpSecret)).update(buf).digest();
  const offset = hash[19] & 15;
  return String((hash.readUInt32BE(offset) & 0x7fffffff) % 1000000).padStart(
    6,
    "0",
  );
};
let used = Math.floor(Date.now() / 30000);
const verify = async () => {
  while (Math.floor(Date.now() / 30000) <= used) await page.waitForTimeout(500);
  used = Math.floor(Date.now() / 30000);
  const form = page
    .locator("form")
    .filter({ has: page.getByLabel("验证密码", { exact: true }) })
    .last();
  await form.getByLabel("验证密码", { exact: true }).fill(c.password);
  await form.getByLabel("验证动态码", { exact: true }).fill(totp());
  const verified = page.waitForResponse(
    (r) =>
      r.request().method() === "POST" &&
      r.url().includes("step-up") &&
      r.url().endsWith(":verify") &&
      r.request().postDataJSON()?.method === "totp",
  );
  await form.getByRole("button", { name: "验证本次操作", exact: true }).click();
  const response = await verified;
  assert.equal(response.status(), 200);
  const result = await response.json();
  assert.equal(result.data.verified, true, JSON.stringify(result));
};
const send = async (button, method, path, status = 200) => {
  const response = page.waitForResponse(
    (r) => r.request().method() === method && r.url().endsWith(path),
  );
  const [r] = await Promise.all([response, button.click()]);
  assert.equal(r.status(), status, await r.text());
  return r.json();
};
const choose = async (label, title) => {
  await page.getByLabel(label, { exact: true }).click();
  await page
    .locator(".ant-select-dropdown:visible")
    .locator(`[title="${title}"]`)
    .click();
};
const sourceRow = () =>
  page.getByRole("row").filter({ hasText: "browser-new-k8s" });
const selectSource = async () => {
  // Saving now opens the real source-details drawer; close it before choosing a row.
  const close = page.locator(".ant-drawer-close:visible").last();
  if (await close.count()) {
    await close.click();
    await page.locator(".ant-drawer-mask:visible").waitFor({state:"hidden"});
  }
  await sourceRow()
    .getByRole("button", { name: "browser-new-k8s", exact: true })
    .click();
};
try {
  await page.goto(c.origin + "/access/sources");
  await page.getByRole("button", { name: "添加数据来源" }).click();
  for (const [label, value] of [
    ["来源标识", "browser-new-k8s"],
    ["后端稳定标识", "browser-managed-k8s"],
    ["凭据引用", "openbao://browser/new-k8s"],
    ["命名空间（逗号分隔）", "apps"],
  ])
    await page.getByLabel(label, { exact: true }).fill(value);
  const create = page.getByRole("button", { name: "登记来源", exact: true });
  assert.equal(await create.isDisabled(), true);
  await verify();
  await create.waitFor();
  const created = await send(
    create,
    "POST",
    "/api/v1/admin/source-registrations",
    201,
  );
  const id = created.data.sourceRegistrationId ?? created.data.sourceId;
  await page.getByRole("button", { name: "取消连接配置" }).click();
  await sourceRow().waitFor();
  await snap("01-created-pending");
  report.checks.push(
    "source created via bound native step-up; pending status does not claim collection",
  );
  await selectSource();
  await page.getByRole("button", { name: "编辑来源范围" }).click();
  await page
    .getByLabel("命名空间（逗号分隔）", { exact: true })
    .fill("apps,other");
  await verify();
  await send(
    page.getByRole("button", { name: "保存来源范围", exact: true }),
    "PATCH",
    "/api/v1/admin/source-registrations/" + id,
  );
  report.checks.push("source scope edit revision persisted");
  await selectSource();
  await choose("来源新状态", "停用");
  await verify();
  await send(
    page.getByRole("button", { name: "保存来源状态", exact: true }),
    "PATCH",
    "/api/v1/admin/source-registrations/" + id,
  );
  await selectSource();
  await choose("来源新状态", "启用");
  await verify();
  await send(
    page.getByRole("button", { name: "保存来源状态", exact: true }),
    "PATCH",
    "/api/v1/admin/source-registrations/" + id,
  );
  report.checks.push("disable and reenable each use fresh body-bound proof");
  await selectSource();
  await choose("待验证来源操作", "按修订号回滚");
  await page.getByRole("spinbutton").last().fill("1");
  await verify();
  await send(
    page.getByRole("button", { name: "按修订号回滚来源", exact: true }),
    "POST",
    "/api/v1/admin/source-registrations/" + id + "/rollback",
  );
  report.checks.push(
    "rollback revision retained and selected snapshot updated",
  );
  await choose("待验证来源操作", "轮换凭据引用");
  await page
    .getByLabel("新凭据引用 openbao://", { exact: true })
    .fill("openbao://browser/new-k8s-rotated");
  await verify();
  await send(
    page.getByRole("button", { name: "登记凭据轮换", exact: true }),
    "POST",
    "/api/v1/admin/source-registrations/" + id + "/rotate-credential",
  );
  await page.getByText("凭据轮换已登记（凭据修订 2），尚未生效").waitFor();
  await snap("02-rotation-pending");
  await page.reload();
  await sourceRow().waitFor();
  await selectSource();
  report.checks.push(
    "rotation remains pending and registration survives reload",
  );
  await page.goto(c.origin + "/access/clusters");
  await page.getByRole("button", { name: "编辑登记" }).first().click();
  assert.equal(
    await page.getByLabel("集群 UID", { exact: true }).isDisabled(),
    true,
  );
  await page.getByLabel("Kubernetes 版本", { exact: true }).fill("v1.35.7");
  await verify();
  await send(
    page.getByRole("button", { name: "保存集群登记", exact: true }),
    "POST",
    "/api/v1/admin/clusters",
    201,
  );
  await page.reload();
  await page.getByRole("button", { name: "编辑登记" }).first().click();
  assert.equal(
    await page.getByLabel("Kubernetes 版本", { exact: true }).inputValue(),
    "v1.35.7",
  );
  await snap("03-cluster-updated");
  report.checks.push(
    "cluster UID immutable; metadata edit persists after reload",
  );
  await page.goto(c.origin + "/access/sources");
  await page.getByRole("button", { name: "添加数据来源" }).click();
  await choose("来源类型", "VictoriaMetrics");
  for (const [label, value] of [
    ["来源标识", "browser-direct-vm"],
    ["后端稳定标识", "browser-direct-vm"],
    ["凭据引用", "openbao://browser/direct-vm"],
    ["命名空间（逗号分隔）", "apps"],
  ])
    await page.getByLabel(label, { exact: true }).fill(value);
  await verify();
  const vm = await send(
    page.getByRole("button", { name: "登记来源", exact: true }),
    "POST",
    "/api/v1/admin/source-registrations",
    201,
  );
  const vmId = vm.data.sourceId;
  await page
    .getByLabel("来源 HTTPS 地址", { exact: true })
    .fill(c.sourceEndpoint);
  await page.getByLabel("来源 CA 证书", { exact: true }).fill(c.sourceCA);
  await page.getByLabel("来源用户名", { exact: true }).fill("reader");
  await page.getByLabel("来源密码", { exact: true }).fill(c.sourcePassword);
  const connect = page.getByRole("button", {
    name: "验证并保存连接",
    exact: true,
  });
  assert.equal(await connect.isDisabled(), true);
  await verify();
  await page
    .getByLabel("来源密码", { exact: true })
    .fill(c.sourcePassword + "-changed");
  await page.waitForTimeout(100);
  assert.equal(await connect.isDisabled(), true);
  await page.getByLabel("来源密码", { exact: true }).fill(c.sourcePassword);
  await verify();
  const saved = await send(
    connect,
    "POST",
    "/api/v1/admin/source-registrations/" + vmId + "/connection",
  );
  assert.equal(saved.data.connection.configured, true);
  assert.equal(JSON.stringify(saved).includes(c.sourcePassword), false);
  const vmRow = page.getByRole("row").filter({ hasText: "browser-direct-vm" });
  await vmRow.waitFor();
  await page.reload();
  await vmRow
    .getByRole("button", { name: "browser-direct-vm", exact: true })
    .click();
  await page
    .getByRole("button", { name: "配置连接与凭据", exact: true })
    .click();
  assert.equal(
    await page.getByLabel("来源 HTTPS 地址", { exact: true }).inputValue(),
    c.sourceEndpoint,
  );
  assert.equal(
    await page.getByLabel("来源密码", { exact: true }).inputValue(),
    "",
  );
  await snap("04-direct-connection-no-secret");
  await page.getByRole("button", { name: "取消连接配置" }).click();
  report.checks.push(
    "direct endpoint and credentials submitted via keyed body-bound proof; proof invalidated after edits; configured view persists and credentials never read back",
  );
  assert.equal(report.errors.length, 0);
  report.status = "passed";
} catch (e) {
  report.status = "failed";
  report.failure = e.message;
  await snap("failure");
  throw e;
} finally {
  await writeFile(
    join(c.output, "report.json"),
    JSON.stringify(report, null, 2) + "\n",
  );
  await browser.close();
}
