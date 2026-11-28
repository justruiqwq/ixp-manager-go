// UI flow test: IP address pools (add network / delete / delete by network)
// and configured MAC addresses per VLAN interface.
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
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); await shot("crud3-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const sel = async (label, option) => { await page.getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

await step("ip addresses: add network, delete one, delete by network", async () => {
  await page.goto(`${base}/admin/ip-addresses?protocol=4&vlan=1`, { waitUntil: "networkidle" });
  await page.locator("tbody tr").first().waitFor({ timeout: 8000 });
  await page.getByPlaceholder("Filter by address, hostname or customer…").fill("10.99");
  await page.getByRole("button", { name: "Add addresses" }).click();
  await page.getByLabel(/^Network/).fill("10.99.0.0/29");
  await shot("crud3-01-ip-add");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.locator("tbody tr", { hasText: "10.99.0.3" }).first().waitFor({ timeout: 8000 });
  if (sql("SELECT COUNT(*) FROM ixp.ipv4address WHERE address LIKE '10.99.0.%'") !== "8") throw new Error("expected 8 addresses");
  // delete a single address
  await page.locator("tbody tr", { hasText: "10.99.0.3" }).first().getByRole("button", { name: "Delete IP address" }).click();
  await page.waitForTimeout(1000);
  if (sql("SELECT COUNT(*) FROM ixp.ipv4address WHERE address = '10.99.0.3'") !== "0") throw new Error("address not deleted");
  // delete by network
  await page.getByRole("button", { name: "Delete by network" }).click();
  await page.getByLabel(/^Network/).fill("10.99.0.0/29");
  await page.getByRole("button", { name: "Preview" }).click();
  await page.getByRole("button", { name: /Delete 7 addresses/ }).waitFor({ timeout: 8000 });
  await shot("crud3-02-ip-delete-network");
  await page.getByRole("button", { name: /Delete 7 addresses/ }).click();
  await page.waitForTimeout(1200);
  if (sql("SELECT COUNT(*) FROM ixp.ipv4address WHERE address LIKE '10.99.0.%'") !== "0") throw new Error("network not deleted");
});

await step("configured MAC addresses: add + delete per VLI", async () => {
  await page.goto(`${base}/admin/layer2-addresses/vli/1`, { waitUntil: "networkidle" });
  await page.getByLabel("Add MAC address(es)").fill("00:1b:21:9a:0c:7f, 00-1B-21-9A-0C-7E");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.locator("tbody tr", { hasText: "00:1b:21:9a:0c:7e" }).first().waitFor({ timeout: 8000 });
  if (sql("SELECT COUNT(*) FROM ixp.l2address WHERE vlan_interface_id=1") !== "2") throw new Error("expected 2 MACs");
  await shot("crud3-03-l2-vli");
  await page.locator("tbody tr", { hasText: "00:1b:21:9a:0c:7f" }).first().getByRole("button", { name: "Delete" }).click();
  await page.locator("tbody tr", { hasText: "00:1b:21:9a:0c:7e" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1000);
  if (sql("SELECT COUNT(*) FROM ixp.l2address WHERE vlan_interface_id=1") !== "0") throw new Error("MACs not deleted");
  await page.goto(`${base}/admin/layer2-addresses`, { waitUntil: "networkidle" });
  await page.getByText("No configured MAC addresses").first().waitFor({ timeout: 8000 });
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
