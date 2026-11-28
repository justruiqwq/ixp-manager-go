// UI flow test for patch panels, docstore and the customer form (superuser).
import { chromium } from "playwright";
import { execSync } from "node:child_process";
import fs from "node:fs";
const base = process.argv[2] || "http://127.0.0.1:8080";
const S = "55VA3EIKPPNRVV4YNCTQ7SIRAXGYIYAA";
const totp = (s) => execSync(`go run ./internal/totp ${s}`).toString().trim();
const out = "/tmp/ixpm-e2e";
fs.mkdirSync(out, { recursive: true });
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const page = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
const bad = [];
page.on("response", (r) => { if (r.status() >= 400 && !r.url().includes("favicon")) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); });
page.on("pageerror", (e) => bad.push("PAGEERROR " + e));
page.on("dialog", (d) => d.accept());
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { const before = bad.length; try { await fn(); console.log("ok   ", name, bad.length > before ? "HTTP errors: " + bad.slice(before).join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n")[0]); await shot("flow-fail-" + name.replace(/\W+/g, "-")); } };
const sel = async (trigger, option) => { await trigger.click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForTimeout(1200);
if (await page.getByText(/Two-factor authentication( required)?/).count()) {
  await page.locator("input[data-input-otp]").first().click(); await page.keyboard.type(totp(S));
  await page.waitForTimeout(300); await page.getByRole("button", { name: /^Verify$/ }).click(); await page.waitForTimeout(1200);
}
await page.waitForURL(/dashboard/, { timeout: 15000 });

// Clean slate: remove any leftover test panel via the API.
await step("cleanup", async () => {
  await cleanupCustomer();
  const panels = await (await page.request.get(`${base}/api/v4/ui/patch-panels`)).json();
  for (const p of panels.filter((x) => x.name === "Flow Panel")) {
    const ports = (await (await page.request.get(`${base}/api/v4/ui/patch-panel-ports?pp=${p.id}`)).json()).ports || [];
    for (const po of ports) await page.request.post(`${base}/api/v4/ui/patch-panel-ports/${po.id}/delete`);
    await page.request.post(`${base}/api/v4/ui/patch-panels/${p.id}/status`, { data: { active: false } });
    await page.request.post(`${base}/api/v4/ui/patch-panels/${p.id}/expunge`);
  }
});

await step("create patch panel via dialog", async () => {
  await page.goto(`${base}/admin/patch-panels`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New patch panel/ }).click();
  await page.getByLabel("Name *").fill("Flow Panel");
  await page.getByLabel("Colocation reference *").fill("FLOW1");
  await sel(page.getByLabel("Rack / cabinet *"), /Cabinet 1/);
  await page.getByLabel("Number of ports *").fill("4");
  await page.getByRole("button", { name: "Create" }).click();
  await page.waitForURL(/\/admin\/patch-panels\/\d+$/, { timeout: 10000 });
  await page.waitForSelector("text=TP.", { timeout: 5000 }).catch(() => {});
  await shot("f01-panel-created");
});

await step("panel detail shows 4 ports (2 duplex pairs)", async () => {
  await page.goto(page.url(), { waitUntil: "networkidle" });
  const rows = await page.locator("tbody tr").count();
  if (rows < 2) throw new Error("expected master ports, got " + rows);
  await shot("f02-panel-detail");
});

await step("allocate port 1 to HEAnet", async () => {
  await page.locator("tbody tr").first().getByTitle("Edit").click();
  await page.waitForTimeout(600);
  await sel(page.getByLabel("State"), "Awaiting X-Connect");
  await sel(page.getByLabel(/Customer \(/), /HEAnet/);
  await page.getByLabel("Description").fill("flow cross connect");
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForTimeout(1500);
  const txt = await page.locator("tbody tr").first().textContent();
  if (!txt.includes("HEAnet")) throw new Error("row does not show HEAnet: " + txt);
  await shot("f03-port-allocated");
});

await step("change port state to Connected via menu", async () => {
  await page.locator("tbody tr").first().locator("button[title='Change state']").click();
  await page.getByRole("option", { name: "Connected", exact: true }).click();
  await page.waitForTimeout(1500);
  const txt = await page.locator("tbody tr").first().textContent();
  if (!txt.includes("Connected")) throw new Error("row not connected: " + txt);
});

await step("upload a file to the port via the view dialog", async () => {
  await page.locator("tbody tr").first().getByTitle("View (history & files)").click();
  await page.waitForTimeout(800);
  fs.writeFileSync("/tmp/flow-loa.txt", "flow loa");
  await page.locator("input[type=file]").setInputFiles("/tmp/flow-loa.txt");
  await page.waitForTimeout(1500);
  await page.getByText("flow-loa.txt").first().waitFor({ timeout: 5000 });
  await shot("f04-port-file");
  await page.keyboard.press("Escape");
});

await step("cease the port → history + reset", async () => {
  await page.locator("tbody tr").first().locator("button[title='Change state']").click();
  await page.getByRole("option", { name: "Ceased", exact: true }).click();
  await page.waitForTimeout(1500);
  await page.locator("tbody tr").first().getByTitle("View (history & files)").click();
  await page.waitForTimeout(800);
  await page.getByText("History").first().waitFor({ timeout: 5000 });
  await page.getByText("HEAnet").first().waitFor({ timeout: 5000 });
  await shot("f05-port-history");
  await page.keyboard.press("Escape");
});

await step("docstore upload via dialog", async () => {
  await page.goto(`${base}/admin/docstore?dir=1`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /Upload file/ }).click();
  await page.waitForTimeout(500);
  fs.writeFileSync("/tmp/flow-doc.md", "# Flow\n\nuploaded by the e2e flow\n");
  await page.locator("input[type=file]").setInputFiles("/tmp/flow-doc.md");
  await page.getByLabel("Name *").fill("flow-doc.md");
  await sel(page.getByLabel("Minimum privilege to view *"), "Customer User");
  await page.getByRole("button", { name: "Upload" }).click();
  await page.waitForTimeout(1500);
  await page.getByText("flow-doc.md").first().waitFor({ timeout: 5000 });
  await shot("f06-docstore-uploaded");
});

await step("docstore view inline + delete", async () => {
  await page.getByTitle("View").first().click();
  await page.waitForTimeout(1200);
  await page.getByText("uploaded by the e2e flow").first().waitFor({ timeout: 5000 });
  await shot("f07-docstore-view");
  await page.keyboard.press("Escape");
  await page.locator("tbody tr", { hasText: "flow-doc.md" }).getByTitle("Delete").click();
  await page.waitForTimeout(1200);
  if (await page.getByText("flow-doc.md").count()) throw new Error("file still listed");
});

await step("customer create via form", async () => {
  await page.goto(`${base}/admin/customers/new`, { waitUntil: "networkidle" });
  await page.getByLabel("Name *", { exact: true }).fill("Flow Co");
  await page.getByLabel("Short name *", { exact: true }).fill("flowco");
  await page.getByLabel("Abbreviated name *", { exact: true }).fill("Flow");
  await page.getByLabel("AS number").fill("64513");
  await page.getByLabel("Peering email").fill("peering@flowco.example");
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForURL(/\/admin\/customers\/\d+\/billing$/, { timeout: 10000 });
  await shot("f08-customer-created");
  await page.getByLabel("Billing contact", { exact: true }).fill("Accounts");
  await page.getByLabel("Registered name", { exact: true }).fill("Flow Co Ltd");
  await sel(page.getByLabel("Billing frequency", { exact: true }), "Monthly");
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForURL(/\/admin\/customers\/\d+$/, { timeout: 10000 });
  await shot("f09-customer-billing-saved");
  await page.getByRole("tab", { name: /Billing/ }).click();
  await page.getByText("Accounts").first().waitFor({ timeout: 5000 });
});

await step("customer edit via form", async () => {
  await page.goto(page.url().replace(/\/admin\/customers\/(\d+).*/, "/admin/customers/$1/edit"), { waitUntil: "networkidle" });
  await page.getByLabel("Name *", { exact: true }).fill("Flow Co Limited");
  await page.getByRole("button", { name: "Save" }).click();
  await page.waitForURL(/\/admin\/customers\/\d+$/, { timeout: 10000 });
  await page.getByRole("link", { name: "Edit" }).first().click();
  await page.waitForURL(/\/edit$/, { timeout: 10000 });
  const v = await page.getByLabel("Name *", { exact: true }).inputValue();
  if (v !== "Flow Co Limited") throw new Error("name not saved: " + v);
  await page.goto(page.url().replace(/\/edit$/, ""));
});

// Cleanup test data through the API.
await step("cleanup", async () => {
  await cleanupCustomer();
  const panels = await (await page.request.get(`${base}/api/v4/ui/patch-panels`)).json();
  for (const p of panels.filter((x) => x.name === "Flow Panel")) {
    const ports = (await (await page.request.get(`${base}/api/v4/ui/patch-panel-ports?pp=${p.id}`)).json()).ports || [];
    for (const po of ports) await page.request.post(`${base}/api/v4/ui/patch-panel-ports/${po.id}/delete`);
    await page.request.post(`${base}/api/v4/ui/patch-panels/${p.id}/status`, { data: { active: false } });
    await page.request.post(`${base}/api/v4/ui/patch-panels/${p.id}/expunge`);
  }
  const d = await (await page.request.get(`${base}/api/v4/ui/docstore/list?dir=1`)).json();
  for (const f of (d.files || []).filter((x) => x.name === "flow-doc.md")) await page.request.delete(`${base}/admin/api/v4/docstore/file/${f.id}`);
  await cleanupCustomer();
});

async function cleanupCustomer() {
  try {
    const rows = execSync(`mysql -uroot -N -e "SELECT id, IFNULL(company_billing_details_id,0), IFNULL(company_registered_detail_id,0) FROM ixp.cust WHERE shortname='flowco'"`).toString().trim().split("\n").filter(Boolean);
    for (const row of rows) {
      const [id, bd, rd] = row.split("\t").map(Number);
      execSync(`mysql -uroot ixp -e "DELETE FROM cust WHERE id = ${id} AND shortname = 'flowco'; DELETE FROM company_billing_detail WHERE id = ${bd}; DELETE FROM company_registration_detail WHERE id = ${rd};"`);
      console.log("removed test customer", id);
    }
  } catch (e) { console.log("customer cleanup failed:", String(e).split("\n")[0]); }
}

console.log("all HTTP errors:", bad.length ? bad : "none");
await browser.close();
