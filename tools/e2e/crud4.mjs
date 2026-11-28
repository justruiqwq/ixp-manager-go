// UI flow test: interface wizard → editor (add PI/VLI/sFlow, LAG, duplicate, delete).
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
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); await shot("crud4-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const lbl = (l) => dlg().getByLabel(new RegExp("^" + esc(l) + "\\s*\\*?$"));
const dlg = () => page.getByRole("dialog");
const sel = async (label, option) => { await dlg().getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).first().click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

// Pre-cleanup: drop interfaces the test created in earlier runs (cust 5, last day) plus their
// now-orphan addresses, and free any switch ports they held.
sql("DELETE FROM ixp.l2address WHERE vlan_interface_id IN (SELECT vli.id FROM ixp.vlaninterface vli JOIN ixp.virtualinterface vi ON vi.id=vli.virtualinterfaceid WHERE vi.custid=5 AND vi.created_at > NOW() - INTERVAL 1 DAY); DELETE FROM ixp.vlaninterface WHERE virtualinterfaceid IN (SELECT id FROM ixp.virtualinterface WHERE custid=5 AND created_at > NOW() - INTERVAL 1 DAY); DELETE FROM ixp.physicalinterface WHERE virtualinterfaceid IN (SELECT id FROM ixp.virtualinterface WHERE custid=5 AND created_at > NOW() - INTERVAL 1 DAY); DELETE FROM ixp.virtualinterface WHERE custid=5 AND created_at > NOW() - INTERVAL 1 DAY; DELETE FROM ixp.ipv4address WHERE vlanid=1 AND address LIKE '10.1.0.20%' AND id NOT IN (SELECT ipv4addressid FROM ixp.vlaninterface WHERE ipv4addressid IS NOT NULL); DELETE FROM ixp.ipv4address WHERE vlanid=2 AND address='10.2.0.77' AND id NOT IN (SELECT ipv4addressid FROM ixp.vlaninterface WHERE ipv4addressid IS NOT NULL); DELETE FROM ixp.ipv6address WHERE address LIKE '2001:db8:1::20%' AND id NOT IN (SELECT ipv6addressid FROM ixp.vlaninterface WHERE ipv6addressid IS NOT NULL); UPDATE ixp.switchport SET type = CASE id WHEN 1 THEN 1 WHEN 2 THEN 1 WHEN 3 THEN 1 WHEN 4 THEN 1 WHEN 5 THEN 1 WHEN 6 THEN 1 WHEN 7 THEN 1 WHEN 8 THEN 1 WHEN 9 THEN 1 WHEN 10 THEN 1 WHEN 11 THEN 1 WHEN 12 THEN 1 WHEN 13 THEN 1 WHEN 14 THEN 1 WHEN 15 THEN 1 WHEN 16 THEN 1 WHEN 17 THEN 1 WHEN 18 THEN 3 WHEN 19 THEN 3 WHEN 20 THEN 1 WHEN 21 THEN 1 WHEN 22 THEN 1 WHEN 23 THEN 1 WHEN 24 THEN 1 WHEN 25 THEN 1 WHEN 26 THEN 1 WHEN 27 THEN 1 WHEN 28 THEN 1 WHEN 29 THEN 1 WHEN 30 THEN 1 WHEN 31 THEN 1 WHEN 32 THEN 1 WHEN 33 THEN 1 WHEN 34 THEN 1 WHEN 35 THEN 1 WHEN 36 THEN 1 WHEN 37 THEN 1 WHEN 38 THEN 1 WHEN 39 THEN 1 WHEN 40 THEN 1 WHEN 41 THEN 1 WHEN 42 THEN 3 WHEN 43 THEN 3 WHEN 44 THEN 1 WHEN 45 THEN 1 WHEN 46 THEN 1 WHEN 47 THEN 1 WHEN 48 THEN 1 WHEN 49 THEN 3 WHEN 50 THEN 3 WHEN 51 THEN 3 WHEN 52 THEN 3 WHEN 53 THEN 3 WHEN 54 THEN 3 WHEN 55 THEN 3 WHEN 56 THEN 3 END WHERE switchid = 1 AND id NOT IN (SELECT switchportid FROM ixp.physicalinterface WHERE switchportid IS NOT NULL)");
// Pick two free switch ports on switch1 (no physical interface).
const free = sql("SELECT GROUP_CONCAT(sp.name) FROM ixp.switchport sp WHERE sp.switchid=1 AND sp.id NOT IN (SELECT switchportid FROM ixp.physicalinterface WHERE switchportid IS NOT NULL) ORDER BY sp.id").split(",");
const PORTA = free[0], PORTB = free[1];
let vi = 0;
await step("wizard: create interface for Imagine", async () => {
  await page.goto(`${base}/admin/interfaces`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New interface/ }).click();
  await sel("Customer", "Imagine (AS25441)");
  await sel("VLAN", /Peering LAN 1/);
  await sel("Switch", "switch1");
  await page.waitForTimeout(600);
  await sel("Switch port", PORTA);
  await page.getByRole("button", { name: "Next" }).click();
  await dlg().locator("input[list]").first().fill("10.1.0.201");
  await lbl("IPv4 hostname").fill("flow.imagine.ie");
  await page.getByRole("button", { name: "Next" }).click();
  await dlg().getByLabel(/IPv6 enabled/).click({ force: true });
  await page.waitForTimeout(300);
  await dlg().locator("input[list]").last().fill("2001:db8:1::201");
  await lbl("IPv6 hostname").fill("flow6.imagine.ie");
  await shot("crud4-01-wizard");
  await page.getByRole("button", { name: "Create" }).click();
  await page.waitForURL(/\/admin\/interfaces\/\d+$/, { timeout: 10000 });
  vi = Number(page.url().split("/").pop());
  if (sql(`SELECT COUNT(*) FROM ixp.virtualinterface WHERE id=${vi} AND custid=5`) !== "1") throw new Error("VI not created");
  if (sql(`SELECT COUNT(*) FROM ixp.vlaninterface WHERE virtualinterfaceid=${vi} AND ipv4addressid IS NOT NULL AND ipv6addressid IS NOT NULL`) !== "1") throw new Error("VLI not created");
  await page.getByText("Physical interfaces").first().waitFor({ timeout: 8000 });
});

await step("editor: add second PI and enable LAG", async () => {
  await page.getByRole("button", { name: "Add physical interface" }).click();
  await sel("Switch", "switch1");
  await page.waitForTimeout(600);
  await sel("Switch port", PORTB);
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: PORTB }).first().waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Edit", exact: true }).first().click();
  await dlg().getByLabel(/LAG framing/).click();
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForTimeout(1200);
  const row = sql(`SELECT CONCAT(lag_framing, ':', COUNT(pi.id)) FROM ixp.virtualinterface vi LEFT JOIN ixp.physicalinterface pi ON pi.virtualinterfaceid = vi.id WHERE vi.id=${vi} GROUP BY vi.id`);
  if (row.split(":")[1] !== "2") throw new Error("expected 2 PIs: " + row);
});

await step("editor: add a second VLI and duplicate it", async () => {
  await page.getByRole("button", { name: "Add VLAN interface" }).click();
  await sel("VLAN", /Peering LAN 2/);
  await dlg().locator("input[list]").first().fill("10.2.0.77");
  await lbl("IPv4 hostname").fill("flow2.imagine.ie");
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: "10.2.0.77" }).first().waitFor({ timeout: 8000 });
  const vli = sql(`SELECT id FROM ixp.vlaninterface WHERE virtualinterfaceid=${vi} AND ipv4addressid=(SELECT id FROM ixp.ipv4address WHERE address='10.2.0.77' AND vlanid=2)`);
  await page.locator("tbody tr", { hasText: "10.2.0.77" }).first().getByRole("button", { name: "Duplicate to another VLAN" }).click();
  await page.waitForTimeout(400);
  await dlg().getByLabel(/Target VLAN/).click();
  await page.getByRole("option", { name: /Peering LAN 1/ }).first().click();
  await page.getByRole("button", { name: "Continue" }).click();
  await page.waitForTimeout(400);
  await dlg().locator("input[list]").first().fill("10.1.0.202");
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: "10.1.0.202" }).first().waitFor({ timeout: 8000 });
  if (sql(`SELECT COUNT(*) FROM ixp.vlaninterface WHERE virtualinterfaceid=${vi}`) !== "3") throw new Error("expected 3 VLIs");
  await page.locator("tbody tr", { hasText: "10.1.0.202" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(800);
});

await step("editor: add + delete sFlow receiver", async () => {
  await page.getByRole("button", { name: "Add sFlow receiver" }).click();
  await lbl("Destination IP").fill("192.0.2.9");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.locator("tbody tr", { hasText: "192.0.2.9:6343" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "192.0.2.9:6343" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(800);
});

await step("delete the virtual interface", async () => {
  await page.getByRole("button", { name: "Delete", exact: true }).first().click();
  await page.waitForURL(/\/admin\/interfaces$/, { timeout: 8000 });
  if (sql(`SELECT COUNT(*) FROM ixp.virtualinterface WHERE id=${vi}`) !== "0") throw new Error("VI still there");
});
sql(`DELETE FROM ixp.ipv4address WHERE address IN ('10.1.0.201','10.2.0.77') AND id NOT IN (SELECT ipv4addressid FROM ixp.vlaninterface WHERE ipv4addressid IS NOT NULL)`);
sql(`DELETE FROM ixp.ipv6address WHERE address='2001:db8:1::201' AND id NOT IN (SELECT ipv6addressid FROM ixp.vlaninterface WHERE ipv6addressid IS NOT NULL)`);
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
