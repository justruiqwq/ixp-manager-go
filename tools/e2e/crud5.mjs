// UI flow test: core bundles (wizard create → add link → delete link → delete).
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
page.on("response", async (r) => { if (r.status() >= 400 && r.request().method() === "POST") console.log("   HTTP", r.status(), r.url().replace(base, ""), r.request().postData()?.slice(0, 300), "=>", (await r.text()).slice(0, 300)); });
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); await shot("crud5-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot ixp -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const dlg = () => page.getByRole("dialog");
const sel = async (label, option) => { await dlg().getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).first().click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };
const lbl = (l) => dlg().getByLabel(new RegExp("^" + esc(l) + "\\s*\\*?$"));
const card = (text) => page.locator("div.rounded-lg.border", { hasText: text }).first();

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

// Pre-cleanup: remove bundles left behind by earlier runs (links → core interfaces →
// PIs → VIs → bundle) and free the switch ports they held.
const cleanup = [
  "DELETE cl FROM ixp.corelinks cl JOIN ixp.corebundles cb ON cb.id = cl.core_bundle_id WHERE cb.description LIKE 'Flow core bundle%'",
  "DELETE ci FROM ixp.coreinterfaces ci JOIN ixp.physicalinterface pi ON pi.id = ci.physical_interface_id JOIN ixp.virtualinterface vi ON vi.id = pi.virtualinterfaceid WHERE vi.custid = 1 AND vi.name = 'Po7' AND vi.created_at > UTC_TIMESTAMP() - INTERVAL 1 DAY",
  "DELETE FROM ixp.physicalinterface WHERE virtualinterfaceid IN (SELECT id FROM ixp.virtualinterface WHERE custid = 1 AND name = 'Po7' AND created_at > UTC_TIMESTAMP() - INTERVAL 1 DAY)",
  "DELETE FROM ixp.virtualinterface WHERE custid = 1 AND name = 'Po7' AND created_at > UTC_TIMESTAMP() - INTERVAL 1 DAY",
  "DELETE FROM ixp.corebundles WHERE description LIKE 'Flow core bundle%'",
  "UPDATE ixp.switchport SET type = CASE id WHEN 1 THEN 1 WHEN 2 THEN 1 WHEN 3 THEN 1 WHEN 4 THEN 1 WHEN 5 THEN 1 WHEN 6 THEN 1 WHEN 7 THEN 1 WHEN 8 THEN 1 WHEN 9 THEN 1 WHEN 10 THEN 1 WHEN 11 THEN 1 WHEN 12 THEN 1 WHEN 13 THEN 1 WHEN 14 THEN 1 WHEN 15 THEN 1 WHEN 16 THEN 1 WHEN 17 THEN 1 WHEN 18 THEN 3 WHEN 19 THEN 3 WHEN 20 THEN 1 WHEN 21 THEN 1 WHEN 22 THEN 1 WHEN 23 THEN 1 WHEN 24 THEN 1 WHEN 25 THEN 1 WHEN 26 THEN 1 WHEN 27 THEN 1 WHEN 28 THEN 1 WHEN 29 THEN 1 WHEN 30 THEN 1 WHEN 31 THEN 1 WHEN 32 THEN 1 WHEN 33 THEN 1 WHEN 34 THEN 1 WHEN 35 THEN 1 WHEN 36 THEN 1 WHEN 37 THEN 1 WHEN 38 THEN 1 WHEN 39 THEN 1 WHEN 40 THEN 1 WHEN 41 THEN 1 WHEN 42 THEN 3 WHEN 43 THEN 3 WHEN 44 THEN 1 WHEN 45 THEN 1 WHEN 46 THEN 1 WHEN 47 THEN 1 WHEN 48 THEN 1 WHEN 49 THEN 3 WHEN 50 THEN 3 WHEN 51 THEN 3 WHEN 52 THEN 3 WHEN 53 THEN 3 WHEN 54 THEN 3 WHEN 55 THEN 3 WHEN 56 THEN 3 END WHERE switchid = 1 AND id NOT IN (SELECT switchportid FROM ixp.physicalinterface WHERE switchportid IS NOT NULL)",
];
for (const q of cleanup) sql(q);
let cb = 0;
await step("create core bundle via wizard", async () => {
  await page.goto(`${base}/admin/core-bundles`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New core bundle/ }).click();
  await dlg().getByLabel(/^Description/).fill("Flow core bundle");
  await dlg().getByLabel(/^Graph title/).fill("Flow Core");
  await sel("Type", "L3-LAG");
  await sel("Customer", /INEX/);
  await lbl("IPv4 subnet").first().fill("10.255.10.0/30");
  await lbl("VI name (side A)").fill("Po7");
  await lbl("VI channel group (side A)").fill("7");
  await lbl("VI name (side B)").fill("Po7");
  await lbl("VI channel group (side B)").fill("7");
  await sel("Switch (side A)", "switch1");
  await page.waitForTimeout(600);
  await sel("Switch port (side A)", /GigabitEthernet(9|10|11|12|13|14|15|16|17|18|19|20)$/);
  const portA = await dlg().getByLabel(/Switch port \(side A\)/).textContent();
  await sel("Switch (side B)", "switch1");
  await page.waitForTimeout(600);
  // pick a different free port on side B
  await dlg().getByLabel(/Switch port \(side B\)/).click();
  const optsB = await page.getByRole("option").allTextContents();
  const portB = optsB.find((o) => o !== portA && /GigabitEthernet/.test(o));
  await page.getByRole("option", { name: portB, exact: true }).first().click();
  await lbl("IPv4 subnet").nth(1).fill("10.255.10.0/30");
  await shot("crud5-01-cb-wizard");
  await dlg().getByRole("button", { name: "Create" }).click();
  await page.locator("text=Flow core bundle").first().waitFor({ timeout: 10000 });
  cb = Number(sql("SELECT MAX(id) FROM ixp.corebundles"));
  if (sql(`SELECT COUNT(*) FROM ixp.corelinks WHERE core_bundle_id=${cb}`) !== "1") throw new Error("link not created");
  if (sql(`SELECT COUNT(*) FROM ixp.virtualinterface WHERE custid=1 AND name='Po7' AND channelgroup=7 AND created_at > UTC_TIMESTAMP() - INTERVAL 5 MINUTE`) !== "2") throw new Error("VIs not created");
});

await step("add + delete a core link", async () => {
  await card("Flow core bundle").getByRole("button", { name: "Add core link" }).click();
  await sel("Switch (side A)", "switch1");
  await page.waitForTimeout(600);
  await dlg().getByLabel(/Switch port \(side A\)/).click();
  const optsA = await page.getByRole("option").allTextContents();
  await page.getByRole("option", { name: optsA.find((o) => /GigabitEthernet/.test(o)), exact: true }).first().click();
  const taken = await dlg().getByLabel(/Switch port \(side A\)/).textContent();
  await sel("Switch (side B)", "switch1");
  await page.waitForTimeout(600);
  await dlg().getByLabel(/Switch port \(side B\)/).click();
  const optsB = await page.getByRole("option").allTextContents();
  await page.getByRole("option", { name: optsB.find((o) => /GigabitEthernet/.test(o) && o !== taken), exact: true }).first().click();
  await dlg().getByRole("button", { name: "Add", exact: true }).click();
  await page.waitForTimeout(1200);
  if (sql(`SELECT COUNT(*) FROM ixp.corelinks WHERE core_bundle_id=${cb}`) !== "2") throw new Error("second link not created");
  await card("Flow core bundle").getByRole("button", { name: "Delete" }).last().click();
  await page.waitForTimeout(1200);
  if (sql(`SELECT COUNT(*) FROM ixp.corelinks WHERE core_bundle_id=${cb}`) !== "1") throw new Error("link not deleted");
});

await step("edit + delete the bundle", async () => {
  await card("Flow core bundle").getByRole("button", { name: "Edit" }).click();
  await dlg().getByLabel(/^Description/).fill("Flow core bundle edited");
  await dlg().getByRole("button", { name: "Save" }).click();
  await page.locator("text=Flow core bundle edited").first().waitFor({ timeout: 10000 });
  await card("Flow core bundle edited").getByRole("button", { name: "Delete" }).first().click();
  await page.waitForTimeout(1200);
  if (sql(`SELECT COUNT(*) FROM ixp.corebundles WHERE id=${cb}`) !== "0") throw new Error("bundle not deleted");
  if (sql("SELECT COUNT(*) FROM ixp.virtualinterface WHERE custid=1 AND name='Po7' AND created_at > UTC_TIMESTAMP() - INTERVAL 5 MINUTE") !== "0") throw new Error("VIs not deleted");
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
