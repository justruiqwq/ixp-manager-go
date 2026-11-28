// UI flow test: settings (.env editor), customer logo / welcome email / delete, patch panel
// emails + LoA PDF, validation, IX-F compare, IRRDB summary/list.
import { chromium } from "playwright";
import { execSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
const base = process.argv[2] || "http://127.0.0.1:8080";
const out = "/tmp/ixpm-e2e";
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const page = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
page.on("dialog", (d) => d.accept());
const bad = [];
page.on("response", (r) => { if (r.status() >= 500) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); });
page.on("pageerror", (e) => bad.push("PAGEERROR " + e));
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); console.log("      toasts:", await page.locator("[data-sonner-toast]").allInnerTexts()); await shot("crud7-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot ixp -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const dlg = () => page.getByRole("dialog");
const lbl = (l) => dlg().getByLabel(new RegExp("^" + esc(l) + "\\s*\\*?$")).first();

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

// logo must be enabled for the flow; remember the .env so it can be restored
const envPath = "/opt/ixpm/demo.env";
const envBackup = readFileSync(envPath, "utf8");
const api = async (path, opts = {}) => {
  const tok = await page.evaluate(async () => { const r = await fetch("/api/v4/csrf-token"); return (await r.json()).token; });
  return page.evaluate(async ({ path, opts, tok }) => {
    const r = await fetch(path, { method: opts.method || "GET", headers: { "Content-Type": "application/json", "X-CSRF-Token": tok }, body: opts.body ? JSON.stringify(opts.body) : undefined });
    return { status: r.status, body: await r.json() };
  }, { path, opts, tok });
};
const settings = await api("/api/v4/ui/settings");
const body = {};
for (const p of settings.body.panels) for (const f of p.fields) body[f.id] = f.type === "radio" ? (f.value ? "1" : "0") : f.value === null ? "" : String(f.value);
body.logo = "1";
const enableLogo = await api("/api/v4/ui/settings", { method: "POST", body });
const cfgNow = await api("/api/v4/ui/config");
if (cfgNow.body.disabled?.logo) throw new Error("logo still disabled after settings POST: " + JSON.stringify(enableLogo).slice(0, 300));

// a patch panel port (with LoA code) for the email / LoA steps
sql("DELETE FROM patch_panel_port WHERE id = 9001; DELETE FROM patch_panel WHERE id = 9001");
sql("INSERT INTO patch_panel (id, cabinet_id, name, colo_reference, cable_type, connector_type, port_prefix, active, colo_pp_type, chargeable, location_notes, created_at, updated_at) VALUES (9001, 1, 'e2e-panel', 'E2E-REF', 1, 1, 'E2E', 1, 1, 1, 'Rack 3 back', NOW(), NOW())");
sql("INSERT INTO patch_panel_port (id, patch_panel_id, customer_id, state, number, colo_circuit_ref, loa_code, description, assigned_at, connected_at, chargeable, owned_by, notes, created_at, updated_at) VALUES (9001, 9001, 5, 3, 1, 'E2E-CIRCUIT', 'E2ELOA123', 'e2e test port', '2026-01-01', '2026-01-02', 1, 1, 'Some notes here', NOW(), NOW())");

try {
  await step("settings: change a value and verify .env + reload", async () => {
    await page.goto(`${base}/admin/settings`, { waitUntil: "networkidle" });
    await page.getByRole("tab", { name: "Route Servers" }).click();
    const input = page.locator("#set-route_servers-rs_min_v4_subnet_size");
    await input.fill("28");
    await page.getByRole("button", { name: "Save Changes" }).click();
    await page.getByText("Settings have been successfully updated").first().waitFor({ timeout: 8000 });
    if (!readFileSync(envPath, "utf8").includes("IXP_IRRDB_MIN_V4_SUBNET_SIZE=28")) throw new Error("value not written to .env");
    const after = await api("/api/v4/ui/settings");
    const f = after.body.panels.flatMap((p) => p.fields).find((x) => x.id === "rs_min_v4_subnet_size");
    if (String(f.value) !== "28") throw new Error("config not reloaded: " + f.value);
  });

  await step("settings: validation error shown inline", async () => {
    await page.locator("#set-route_servers-rs_min_v4_subnet_size").fill("40");
    await page.getByRole("button", { name: "Save Changes" }).click();
    await page.getByText("must be between 1 and 32").first().waitFor({ timeout: 8000 });
    await page.locator("#set-route_servers-rs_min_v4_subnet_size").fill("28");
    await page.getByRole("button", { name: "Save Changes" }).click();
    await page.waitForTimeout(800);
  });

  await step("customer: logo upload + delete", async () => {
    await page.goto(`${base}/admin/customers/5`, { waitUntil: "networkidle" });
    await page.getByRole("button", { name: "Logo" }).first().click();
    await dlg().getByText("Customer logo").waitFor({ timeout: 8000 });
    const hasLogo = await dlg().locator("img").count();
    if (!hasLogo) {
      await dlg().locator("input[type=file]").setInputFiles("/tmp/logo.png");
      await page.getByText("Logo uploaded.").first().waitFor({ timeout: 8000 });
      await dlg().locator("img").waitFor({ timeout: 8000 });
    }
    await shot("crud7-01-logo");
    await dlg().getByRole("button", { name: "Delete" }).click();
    await page.getByText("Logo deleted.").first().waitFor({ timeout: 8000 });
    if (sql("SELECT COUNT(*) FROM logos") !== "0") throw new Error("logo row still there");
    await dlg().getByRole("button", { name: "Close" }).click();
  });

  await step("customer: welcome email dialog prefilled + send", async () => {
    await page.getByRole("button", { name: "Welcome email" }).click();
    await dlg().getByText("Send Welcome Email").waitFor({ timeout: 8000 });
    await dlg().getByLabel(/^To$/).waitFor({ timeout: 8000 });
    await page.waitForFunction(() => { const ta = document.querySelector('[role=dialog] textarea'); return ta && ta.value.length > 100; }, null, { timeout: 8000 });
    const body = await dlg().locator("textarea").inputValue();
    if (!body.includes("Operations Welcome E-mail")) throw new Error("template not rendered");
    await dlg().getByLabel(/^To$/).fill("noc@example.com");
    await dlg().getByRole("button", { name: "Send" }).click();
    await page.getByText("Welcome email sent.").first().waitFor({ timeout: 8000 });
  });

  await step("customer: delete recap + delete", async () => {
    // create a throwaway customer through the form (as flows.mjs does)
    await page.goto(`${base}/admin/customers/new`, { waitUntil: "networkidle" });
    await page.getByLabel("Name *", { exact: true }).fill("E2E Delete Co");
    await page.getByLabel("Short name *", { exact: true }).fill("e2edel");
    await page.getByLabel("Abbreviated name *", { exact: true }).fill("E2E Delete");
    await page.getByLabel("AS number").fill("65099");
    await page.getByLabel("Peering email").fill("peering@e2edel.example");
    await page.getByRole("button", { name: "Save" }).click();
    await page.waitForURL(/\/admin\/customers\/\d+\/billing$/, { timeout: 10000 });
    const id = Number(page.url().split("/")[5]);
    await page.getByLabel("Billing contact", { exact: true }).fill("Accounts");
    await page.getByLabel("Registered name", { exact: true }).fill("E2E Delete Co Ltd");
    await page.getByRole("button", { name: "Save" }).click();
    await page.waitForURL(/\/admin\/customers\/\d+$/, { timeout: 10000 });
    await page.goto(`${base}/admin/customers/${id}`, { waitUntil: "networkidle" });
    await page.getByRole("button", { name: "Delete" }).first().click();
    await dlg().getByText("Delete Customer").waitFor({ timeout: 8000 });
    await dlg().getByText(/Deleting a customer removes/).waitFor({ timeout: 8000 });
    await dlg().locator("#del-confirm").fill("e2edel");
    await shot("crud7-02-delete-recap");
    await dlg().getByRole("button", { name: "Delete" }).click();
    await page.waitForURL(/\/admin\/customers$/, { timeout: 10000 });
    await page.getByText(/deleted/).first().waitFor({ timeout: 8000 });
    if (sql(`SELECT COUNT(*) FROM cust WHERE id=${id}`) !== "0") throw new Error("customer still there");
  });

  await step("patch panel port: LoA PDF + email dialog", async () => {
    await page.goto(`${base}/patch-panel-port/9001`, { waitUntil: "networkidle" });
    const pdf = await page.request.get(`${base}/api/v4/ui/patch-panel-ports/9001/loa.pdf`);
    if (pdf.status() !== 200 || !(await pdf.body()).subarray(0, 5).toString().startsWith("%PDF")) throw new Error("LoA PDF not served: " + pdf.status());
    await page.getByRole("button", { name: "LoA email" }).click();
    await dlg().getByText("LoA email").first().waitFor({ timeout: 8000 });
    await page.waitForFunction(() => { const ta = document.querySelector('[role=dialog] textarea'); return ta && ta.value.length > 100; }, null, { timeout: 8000 });
    const body = await dlg().locator("textarea").inputValue();
    if (!body.includes("requested a LoA")) throw new Error("LoA template not rendered");
    await dlg().getByLabel(/^To$/).fill("noc@example.com");
    await dlg().getByLabel(/Attach the LoA as a PDF/).click();
    await page.getByRole("button", { name: "Send" }).click();
    await page.getByText("Email sent.").first().waitFor({ timeout: 8000 });
  });

  await step("validation page runs the suites", async () => {
    await page.goto(`${base}/admin/validation`, { waitUntil: "networkidle" });
    await page.getByText("Basic validations").first().waitFor({ timeout: 60000 });
    await page.getByText(/\.env file exists/).first().waitFor({ timeout: 10000 });
    await page.getByText("Security settings").first().waitFor({ timeout: 10000 });
    await shot("crud7-03-validation");
  });

  await step("IX-F compare page lists sources", async () => {
    await page.goto(`${base}/admin/utils/ixf-compare`, { waitUntil: "networkidle" });
    await page.getByLabel(/^Source A$/).click();
    await page.getByRole("option", { name: "INEX LAN1", exact: true }).click();
    await page.getByLabel(/^Source B$/).click();
    await page.getByRole("option", { name: "LONAP", exact: true }).click();
    await page.getByRole("button", { name: "Compare" }).click();
    // no outbound network in CI: the page reports the failure rather than crashing
    await page.waitForTimeout(3000);
    await shot("crud7-04-ixf-compare");
  });

  await step("IRRDB summary + list", async () => {
    await page.goto(`${base}/admin/irrdb`, { waitUntil: "networkidle" });
    await page.locator("tbody tr", { hasText: "Imagine" }).first().waitFor({ timeout: 8000 });
    await page.locator("tbody tr", { hasText: "Imagine" }).first().locator("td").nth(2).locator("a").click();
    await page.waitForURL(/\/admin\/irrdb\/5\/prefix\/4$/, { timeout: 8000 });
    await page.locator("tbody tr").first().waitFor({ timeout: 8000 });
    const n = sql("SELECT COUNT(*) FROM irrdb_prefix WHERE customer_id=5 AND protocol=4");
    if (Number(n) < 1) throw new Error("no prefixes listed");
    await shot("crud7-05-irrdb-list");
  });

  await step("statistics pages render", async () => {
    for (const p of ["/statistics/members/5", "/statistics/p2p-table?custid=5", "/admin/statistics/league-table", "/admin/statistics/utilisation"]) {
      await page.goto(`${base}${p}`, { waitUntil: "networkidle" });
      await page.waitForTimeout(500);
      if ((await page.locator("text=Something went wrong").count()) > 0) throw new Error("error on " + p);
    }
    await page.goto(`${base}/statistics/members/5`, { waitUntil: "networkidle" });
    await page.locator("img").first().waitFor({ timeout: 8000 });
  });
} finally {
  writeFileSync(envPath, envBackup);
  sql("DELETE FROM patch_panel_port WHERE id = 9001; DELETE FROM patch_panel WHERE id = 9001; DELETE FROM logos");
  console.log("server errors:", bad.length ? bad : "none");
  await browser.close();
}
