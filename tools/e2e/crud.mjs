// UI flow test for the infrastructure create / edit / delete dialogs
// (routers, switches, locations, VLANs). Cleans up after itself.
import { chromium } from "playwright";
import { execSync } from "node:child_process";
const base = process.argv[2] || "http://127.0.0.1:8080";
const out = "/tmp/ixpm-e2e";
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const page = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
page.on("dialog", (d) => d.accept());
const bad = [];
page.on("response", (r) => { if (r.status() >= 500) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); });
page.on("pageerror", (e) => bad.push("PAGEERROR " + e));
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n")[0]); await shot("crud-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const sel = async (label, option) => { await page.getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });
const sql = (q) => execSync(`mysql -uroot -N -e "${q}"`).toString().trim();

await step("create router via dialog", async () => {
  await page.goto(`${base}/admin/routers`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New router/ }).click();
  await page.getByLabel(/^Handle\s*\*?$/).fill("Flow RS");
  await sel("VLAN", /Peering LAN 1/);
  await sel("Protocol", "IPv4");
  await sel("Type", "Route Server");
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow Route Server");
  await page.getByLabel(/^Short\ name\s*\*?$/).fill("flowrs");
  await page.getByLabel(/^Router\ ID\ \(IPv4\)\s*\*?$/).fill("192.0.2.250");
  await page.getByLabel(/^Peering\ IP\s*\*?$/).fill("192.0.2.250");
  await page.getByLabel(/^ASN\s*\*?$/).fill("65501");
  await sel("Software", "Bird v2");
  await page.getByLabel(/^Template\s*\*?$/).fill("api/v4/router/server/bird2-2025/standard");
  await page.getByLabel(/^Management\ host\s*\*?$/).fill("flowrs.mgmt.example.net");
  await sel("API type", "Bird's Eye");
  await page.getByLabel(/^API\ URL\s*\*?$/).fill("https://flowrs-be.example.net/api");
  await sel("Looking glass access", "Customer User");
  await page.getByLabel(/^RPKI\s*\*?$/).click();
  await shot("crud-01-router-form");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "flowrs" }).first().waitFor({ timeout: 8000 });
  const row = sql("SELECT handle, protocol, software, rpki, api_type, lg_access FROM ixp.routers WHERE shortname='flowrs'");
  if (row !== "flowrs\t4\t6\t1\t1\t1") throw new Error("unexpected row: " + row);
});

await step("edit router via dialog", async () => {
  await page.locator("tbody tr", { hasText: "flowrs" }).first().getByRole("button", { name: "Edit" }).click();
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow RS renamed");
  await sel("Protocol", "IPv6");
  await page.getByLabel(/^Peering\ IP\s*\*?$/).fill("2001:db8::250");
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: "2001:db8::250" }).first().waitFor({ timeout: 8000 });
  const row = sql("SELECT protocol, peering_ip FROM ixp.routers WHERE shortname='flowrs'");
  if (row !== "6\t2001:db8::250") throw new Error("unexpected row: " + row);
});

await step("validation errors shown", async () => {
  await page.locator("tbody tr", { hasText: "flowrs" }).first().getByRole("button", { name: "Edit" }).click();
  await page.getByLabel(/^Peering\ IP\s*\*?$/).fill("not-an-ip");
  await page.getByRole("button", { name: "Save" }).click();
  await page.getByText("The peering ip must be a valid IP address.").first().waitFor({ timeout: 8000 });
  await shot("crud-02-router-errors");
  await page.getByRole("button", { name: "Cancel" }).click();
});

await step("delete router", async () => {
  await page.locator("tbody tr", { hasText: "flowrs" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1200);
  const n = sql("SELECT COUNT(*) FROM ixp.routers WHERE shortname='flowrs'");
  if (n !== "0") throw new Error("router still present");
});

await step("create + delete location", async () => {
  await page.goto(`${base}/admin/locations`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New facility/ }).click();
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow DC");
  await page.getByLabel(/^Short\ name\s*\*?$/).fill("flowdc");
  await page.getByLabel(/^Tag\s*\*?$/).fill("FLOW");
  await page.getByLabel(/^City\s*\*?$/).fill("Dublin");
  await page.getByLabel(/^Country\s*\*?$/).fill("IE");
  await shot("crud-03-location-form");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "flowdc" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "flowdc" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1200);
  const n = sql("SELECT COUNT(*) FROM ixp.location WHERE shortname='flowdc'");
  if (n !== "0") throw new Error("location still present");
});

await step("create + delete switch", async () => {
  await page.goto(`${base}/admin/switches`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New switch/ }).click();
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow Switch");
  await page.getByLabel(/^Hostname\s*\*?$/).fill("flowsw.example.net");
  await sel("Rack", /Cabinet 1/);
  await sel("Vendor", /Cisco/);
  await sel("Infrastructure", /Infrastructure #1/);
  await page.getByLabel(/^SNMP\ community\s*\*?$/).fill("public");
  await page.getByLabel(/^IPv4\ address\s*\*?$/).fill("192.0.2.251");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "flowsw.example.net" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "flowsw.example.net" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1200);
  const n = sql("SELECT COUNT(*) FROM ixp.switch WHERE hostname='flowsw.example.net'");
  if (n !== "0") throw new Error("switch still present");
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
