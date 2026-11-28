// UI flow test: console servers + connections, colocated equipment, logs viewer, login history, search.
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
page.on("response", async (r) => { if (r.status() >= 400 && r.request().method() !== "GET") console.log("   HTTP", r.status(), r.url().replace(base, ""), "=>", (await r.text()).slice(0, 200)); });
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); await shot("crud6-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot ixp -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const dlg = () => page.getByRole("dialog");
const lbl = (l) => dlg().getByLabel(new RegExp("^" + esc(l) + "\\s*\\*?$")).first();
const sel = async (label, option) => { await dlg().getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).first().click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

// cleanup leftovers
for (const q of ["DELETE FROM consoleserverconnection WHERE console_server_id IN (SELECT id FROM console_server WHERE name LIKE 'cs-e2e%')", "DELETE FROM console_server WHERE name LIKE 'cs-e2e%'", "DELETE FROM custkit WHERE name LIKE 'e2e-kit%'"]) sql(q);

await step("console server: create", async () => {
  await page.goto(`${base}/admin/console-servers`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New console server/ }).click();
  await lbl("Name").fill("cs-e2e-1");
  await lbl("Hostname").fill("cs-e2e-1.example.com");
  await sel("Rack", /Cabinet 1/);
  await sel("Vendor", "Cisco Systems");
  await lbl("Model").fill("ASR 900");
  await shot("crud6-01-cs-form");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("text=cs-e2e-1").first().waitFor({ timeout: 8000 });
  if (sql("SELECT COUNT(*) FROM console_server WHERE name='cs-e2e-1' AND hostname='cs-e2e-1.example.com'") !== "1") throw new Error("not created");
});

await step("console server: validation (duplicate name, bad hostname)", async () => {
  await page.getByRole("button", { name: /New console server/ }).click();
  await lbl("Name").fill("cs-e2e-1");
  await lbl("Hostname").fill("not a host");
  await sel("Rack", /Cabinet 1/);
  await sel("Vendor", "Cisco Systems");
  await page.getByRole("button", { name: "Create" }).click();
  await dlg().getByText("The name has already been taken.").waitFor({ timeout: 8000 });
  await dlg().getByText("The hostname must be a valid host name.").waitFor({ timeout: 8000 });
  await dlg().getByRole("button", { name: "Cancel" }).click();
});

await step("console server: detail + add connection", async () => {
  await page.locator("a", { hasText: "cs-e2e-1" }).first().click();
  await page.getByText("ASR 900").first().waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: /New console server connection/ }).click();
  await sel("Customer", "Imagine");
  await lbl("Description").fill("Imagine border router console");
  await lbl("Port").fill("3");
  await sel("Speed (baud)", "9600");
  await sel("Parity", "none");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "Imagine border router console" }).first().waitFor({ timeout: 8000 });
  if (sql("SELECT CONCAT(console_server_id,':',speed,':',parity) FROM consoleserverconnection WHERE description='Imagine border router console'") === "") throw new Error("connection not created");
});

await step("console server: duplicate port rejected", async () => {
  await page.getByRole("button", { name: /New console server connection/ }).click();
  await sel("Customer", "Imagine");
  await lbl("Description").fill("dup");
  await lbl("Port").fill("3");
  await page.getByRole("button", { name: "Create" }).click();
  await dlg().getByText("This port is already used by this console server.").waitFor({ timeout: 8000 });
  await dlg().getByRole("button", { name: "Cancel" }).click();
});

await step("connections page: filter by server + edit connection", async () => {
  await page.goto(`${base}/admin/console-server-connections`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "Imagine border router console" }).first().waitFor({ timeout: 8000 });
  await page.getByLabel(/^Console server$/).click();
  await page.getByRole("option", { name: "cs-e2e-1", exact: true }).click();
  await page.locator("tbody tr", { hasText: "Imagine border router console" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "Imagine border router console" }).first().getByRole("button", { name: "Edit" }).click();
  await lbl("Port").fill("4");
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: "Imagine border router console" }).first().locator("td", { hasText: "4" }).first().waitFor({ timeout: 8000 });
  if (sql("SELECT port FROM consoleserverconnection WHERE description='Imagine border router console'") !== "4") throw new Error("not updated");
});

await step("console server: delete cascades connections", async () => {
  await page.goto(`${base}/admin/console-servers`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "cs-e2e-1" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1000);
  if (sql("SELECT COUNT(*) FROM console_server WHERE name='cs-e2e-1'") !== "0") throw new Error("server still there");
  if (sql("SELECT COUNT(*) FROM consoleserverconnection WHERE description='Imagine border router console'") !== "0") throw new Error("connection still there");
});

await step("colocated equipment: create + delete", async () => {
  await page.goto(`${base}/admin/cust-kit`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New colocated equipment/ }).click();
  await lbl("Name").fill("e2e-kit-1");
  await sel("Customer", "Imagine");
  await sel("Rack", /Cabinet 1/);
  await lbl("Description").fill("test firewall");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "e2e-kit-1" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "e2e-kit-1" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(800);
  if (sql("SELECT COUNT(*) FROM custkit WHERE name='e2e-kit-1'") !== "0") throw new Error("kit still there");
});

await step("logs: filter by model + view entry", async () => {
  await page.goto(`${base}/admin/logs`, { waitUntil: "networkidle" });
  await page.getByLabel(/^Model$/).click();
  await page.getByRole("option", { name: "ConsoleServer", exact: true }).click();
  await page.waitForTimeout(800);
  const rows = await page.locator("tbody tr").allInnerTexts();
  if (!rows.length) throw new Error("no log rows for ConsoleServer");
  if (rows.some((r) => !r.includes("ConsoleServer"))) throw new Error("unrelated rows shown");
  if (!rows[0].includes("cs-e2e-1")) throw new Error("subject missing: " + rows[0]);
  await page.locator("tbody tr").first().click();
  await dlg().getByText("Log entry").first().waitFor({ timeout: 8000 });
  await dlg().getByText("cs-e2e-1").first().waitFor({ timeout: 8000 });
  await shot("crud6-02-log-view");
  await page.keyboard.press("Escape");
});

await step("login history: list + user view", async () => {
  await page.goto(`${base}/admin/login-history`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "travis" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "travis" }).first().click();
  await page.waitForURL(/\/admin\/login-history\/\d+$/, { timeout: 8000 });
  await page.getByText("127.0.0.1").first().waitFor({ timeout: 8000 });
});

await step("search: customer wildcard, as number, username, ip", async () => {
  await page.getByLabel(/^Search$/).first().fill("imagine");
  await page.keyboard.press("Enter");
  await page.waitForURL(/\/search\?q=imagine/, { timeout: 8000 });
  await page.locator("a", { hasText: "Imagine" }).first().waitFor({ timeout: 8000 });
  for (const [q, expect] of [["as25441", "Imagine"], ["@travis", "travis"], ["10.1.0.10", "heanet"]]) {
    await page.goto(`${base}/search?q=${encodeURIComponent(q)}`, { waitUntil: "networkidle" });
    await page.locator("text=" + expect).first().waitFor({ timeout: 8000 });
  }
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
