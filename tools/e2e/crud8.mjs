// UI flow test: Peering Manager, route server filters (staged/commit/revert),
// notes (unread / watch), profile preferences, standalone lists, router status,
// logos gallery, registration, public content, private VLANs, orphaned interfaces.
import { chromium } from "playwright";
import { execSync } from "node:child_process";
const base = process.argv[2] || "http://127.0.0.1:8080";
const out = "/tmp/ixpm-e2e";
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const bad = [];
const shot = (n) => page.screenshot({ path: `${out}/${n}.png` });
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); console.log("      toasts:", await page.locator("[data-sonner-toast]").allInnerTexts()); await shot("crud8-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot ixp -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const dlg = () => page.getByRole("dialog");
const lbl = (l) => dlg().getByLabel(new RegExp("^" + esc(l) + "\\s*\\*?$")).first();
const sel = async (label, option) => { await dlg().getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).first().click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };
let page = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
const arm = (p) => { p.on("dialog", (d) => d.accept()); p.on("response", async (r) => { if (r.request().method() === "POST" && r.url().includes("rs-filters") && r.status() >= 400) console.log("      HTTP", r.status(), r.request().postData(), (await r.text()).slice(0, 200)); }); p.on("response", (r) => { if (r.status() >= 500) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); }); p.on("pageerror", (e) => bad.push("PAGEERROR " + e)); };
arm(page);
const login = async (u) => { const ctx = await browser.newContext({ viewport: { width: 1366, height: 900 } }); const np = await ctx.newPage(); arm(np); await np.goto(`${base}/login`, { waitUntil: "networkidle" }); await np.fill("#username", u); await np.fill("#password", "IXPmanager2026!"); await np.click("button[type=submit]"); await np.waitForURL(/dashboard/, { timeout: 15000 }); await page.context().close(); page = np; };

await login("travis");

await step("rs filters: customers list → customer list in sync", async () => {
  await page.goto(`${base}/admin/rs-filters`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().locator("a").first().click();
  await page.waitForURL(/\/admin\/rs-filters\/2$/, { timeout: 8000 });
  await page.getByText("Staged and production filters are in sync.").waitFor({ timeout: 8000 });
  if (await page.locator("tbody tr").count() !== 6) throw new Error("expected 6 production filters");
  await shot("crud8-01-rs-filters");
});

await step("rs filters: stage, edit, reorder, commit, revert", async () => {
  // start from a clean slate for cust 5 (Imagine)
  sql("DELETE FROM route_server_filters WHERE customer_id=5; DELETE FROM route_server_filters_prod WHERE customer_id=5");
  await page.goto(`${base}/admin/rs-filters/5`, { waitUntil: "networkidle" });
  await page.getByText("No route server filters configured").waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Add a new filter" }).click();
  await sel("Peer", "All Peers"); await sel("VLAN", "All LANs"); await dlg().getByLabel(/^Protocol/).click(); await page.getByRole("option", { name: "IPv4", exact: true }).click();
  await dlg().getByLabel(/Advertised prefix/).first().fill("*"); await dlg().getByLabel(/Received prefix/).first().fill("192.0.2.16/28");
  await dlg().getByLabel(/^Advertise action/).click(); await page.getByRole("option", { name: "Prepend My ASN x1", exact: true }).click();
  await dlg().getByLabel(/^Receive action/).click(); await page.getByRole("option", { name: "Do Not Receive (Drop)", exact: true }).click();
  await page.getByRole("button", { name: "Create" }).click();
  await page.getByText("Route Server Filter created").waitFor({ timeout: 8000 });
  await page.locator("tbody tr", { hasText: "192.0.2.16/28" }).first().waitFor({ timeout: 8000 });
  await page.getByText("You have staged changes that have not been committed to production.").waitFor({ timeout: 8000 });
  // second filter
  await page.getByRole("button", { name: "Add a new filter" }).click();
  await sel("Peer", "HEAnet"); await sel("VLAN", "Peering LAN 1"); await dlg().getByLabel(/^Protocol/).click(); await page.getByRole("option", { name: "IPv6", exact: true }).click();
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().waitFor({ timeout: 8000 });
  if (await page.locator("tbody tr").count() !== 2) throw new Error("expected 2 staged filters");
  // reorder: move the HEAnet filter up
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().getByRole("button", { name: "Move up" }).click();
  await page.getByText("Route server filter moved up").waitFor({ timeout: 8000 });
  const first = await page.locator("tbody tr").first().innerText();
  if (!first.includes("HEAnet")) throw new Error("order not changed: " + first);
  // edit
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().getByRole("button", { name: "Edit" }).click();
  await dlg().getByLabel(/Received prefix/).first().fill("2001:db8::/48");
  await page.getByRole("button", { name: "Save Changes" }).click();
  await page.getByText("Route Server Filter updated").waitFor({ timeout: 8000 });
  // toggle
  await page.locator("tbody tr", { hasText: "2001:db8::/48" }).first().getByRole("button", { name: "Disable" }).click();
  await page.getByText("Route server filter disabled.").waitFor({ timeout: 8000 });
  // validation error
  await page.getByRole("button", { name: "Add a new filter" }).click();
  await sel("Peer", "All Peers"); await dlg().getByLabel(/^Protocol/).click(); await page.getByRole("option", { name: "IPv4", exact: true }).click();
  await dlg().getByLabel(/Received prefix/).first().fill("10.0.0.0/8");
  await page.getByRole("button", { name: "Create" }).click();
  await dlg().getByText(/must be at least a \/(24|28)/).first().waitFor({ timeout: 8000 });
  await dlg().getByRole("button", { name: "Cancel" }).click();
  // commit
  await page.getByRole("button", { name: "Commit Changes to Production" }).click();
  await page.getByText(/Staged changes commited/).waitFor({ timeout: 8000 });
  await page.getByText("Staged and production filters are in sync.").waitFor({ timeout: 8000 });
  if (sql("SELECT COUNT(*) FROM route_server_filters_prod WHERE customer_id=5") !== "2") throw new Error("prod not written");
  // stage a delete then revert
  await page.locator("tbody tr", { hasText: "192.0.2.16/28" }).first().getByRole("button", { name: "Delete" }).click();
  await page.getByText("Route server filter deleted.").waitFor({ timeout: 8000 });
  await page.getByText("You have staged changes").waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Revert Changes" }).click();
  await page.getByText("Staged changes reverted.").waitFor({ timeout: 8000 });
  if (sql("SELECT COUNT(*) FROM route_server_filters WHERE customer_id=5") !== "2") throw new Error("revert did not restore");
  sql("DELETE FROM route_server_filters WHERE customer_id=5; DELETE FROM route_server_filters_prod WHERE customer_id=5");
});

await step("rs filters: member page (customer admin) shows own filters", async () => {
  sql("DELETE FROM route_server_filters WHERE customer_id=5; DELETE FROM route_server_filters_prod WHERE customer_id=5");
  await login("imcustadmin");
  await page.goto(`${base}/rs-filtering`, { waitUntil: "networkidle" });
  await page.getByText("No route server filters configured").waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Add a new filter" }).click();
  await sel("Peer", "All Peers"); await dlg().getByLabel(/^Protocol/).click(); await page.getByRole("option", { name: "IPv4", exact: true }).click();
  await page.getByRole("button", { name: "Create" }).click();
  await page.getByText("Route Server Filter created").waitFor({ timeout: 8000 });
  sql("DELETE FROM route_server_filters WHERE customer_id=5");
  await login("travis");
});

await step("peering manager: tabs + mark + notes + email (member)", async () => {
  await login("imcustadmin");
  await page.goto(`${base}/peering-manager`, { waitUntil: "networkidle" });
  await page.getByRole("tab", { name: "Peered" }).click();
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().waitFor({ timeout: 8000 });
  // mark HEAnet as rejected, then peered again
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().getByRole("button", { name: /Mark/ }).click();
  await page.getByRole("menuitem", { name: "Move to Rejected / Ignored" }).click();
  await page.getByText(/Ignored \/ rejected flag set for HEAnet/).waitFor({ timeout: 8000 });
  await page.getByRole("tab", { name: "Rejected / Ignored" }).click();
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().waitFor({ timeout: 8000 });
  // notes
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().getByRole("button", { name: "Notes" }).click();
  await dlg().getByText("Peering notes").waitFor({ timeout: 8000 });
  await dlg().locator("textarea").fill("## Notes\n- sent request 2026-01-01");
  await dlg().getByRole("button", { name: "Save notes" }).click();
  await page.getByText("Peering notes updated for HEAnet").waitFor({ timeout: 8000 });
  if (!sql("SELECT notes FROM peering_manager WHERE custid=5 AND peerid=2").includes("sent request")) throw new Error("notes not saved");
  // email: mark sent (no SMTP side effects), then send to me
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().getByRole("button", { name: "Request Peering" }).click();
  await dlg().getByText("Request Peering").waitFor({ timeout: 8000 });
  await page.waitForFunction(() => { const ta = document.querySelector('[role=dialog] textarea'); return ta && ta.value.length > 100; }, null, { timeout: 8000 });
  const body = await dlg().locator("textarea").inputValue();
  if (!body.includes("Peering Team")) throw new Error("template not rendered");
  await dlg().getByRole("button", { name: "Mark Sent" }).click();
  await page.getByText("Peering request marked as sent in your Peering Manager.").waitFor({ timeout: 8000 });
  if (sql("SELECT emails_sent FROM peering_manager WHERE custid=5 AND peerid=2") !== "1") throw new Error("emails_sent not incremented");
  await shot("crud8-02-peering-manager");
  sql("DELETE FROM peering_manager WHERE custid=5");
  await login("travis");
});

await step("notes: unread list, watch toggles, read all", async () => {
  await page.goto(`${base}/admin/customers/5?tab=notes`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: "Watch All" }).waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Watch All" }).click();
  await page.getByText("Watching for note changes").waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Unwatch All" }).click();
  await page.getByText("No longer watching for note changes").waitFor({ timeout: 8000 });
  await page.goto(`${base}/admin/customer-note/unread`, { waitUntil: "networkidle" });
  await page.getByText("Unread notes").first().waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Mark all as read" }).click();
  await page.getByText("All notes have been mark as read.").waitFor({ timeout: 8000 });
  await page.getByText("No unread notes").waitFor({ timeout: 8000 });
});

await step("profile: notification preference", async () => {
  await page.goto(`${base}/profile`, { waitUntil: "networkidle" });
  await page.getByText("Customer notes notification").waitFor({ timeout: 8000 });
  await page.getByLabel("Watched customers / notes only").check();
  await page.getByRole("button", { name: "Save notification preference" }).click();
  await page.getByText("Notification preference updated.").waitFor({ timeout: 8000 });
  await page.getByRole("button", { name: "Save notification preference" }).click(); // (idempotent)
  await page.getByText("Mailing list subscriptions is not enabled.").waitFor({ timeout: 8000 });
  if (!sql("SELECT prefs FROM user WHERE id=1").includes("watched")) throw new Error("pref not saved");
  await page.getByLabel("All notes").check(); await page.getByRole("button", { name: "Save notification preference" }).click();
  await page.waitForTimeout(500);
});

await step("standalone lists + router status + logos gallery render", async () => {
  await page.goto(`${base}/admin/physical-interfaces`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "HEAnet" }).first().waitFor({ timeout: 8000 });
  await page.goto(`${base}/admin/vlan-interfaces`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "Peering LAN 1" }).first().waitFor({ timeout: 8000 });
  await page.goto(`${base}/admin/sflow-receivers`, { waitUntil: "networkidle" });
  await page.getByText("sFlow receivers").first().waitFor({ timeout: 8000 });
  await page.goto(`${base}/admin/routers/status`, { waitUntil: "networkidle" });
  await page.locator("tbody tr", { hasText: "rs1-lan1-ipv4" }).first().waitFor({ timeout: 8000 });
  await page.goto(`${base}/admin/logos`, { waitUntil: "networkidle" });
  await page.getByText("Member logos").first().waitFor({ timeout: 8000 });
});

await step("registration page + public content", async () => {
  await page.goto(`${base}/admin/ixp-registration`, { waitUntil: "networkidle" });
  await page.getByText("Register your IXP").first().waitFor({ timeout: 20000 });
  await page.goto(`${base}/public-content/support`, { waitUntil: "networkidle" });
  await page.getByText("Support / Contact Details").waitFor({ timeout: 8000 });
  await page.goto(`${base}/content/1/grant-custuser`, { waitUntil: "networkidle" });
  await page.getByText("Requested page not found").waitFor({ timeout: 8000 });
});

await step("private VLANs view + orphaned interfaces toggle", async () => {
  await page.goto(`${base}/admin/vlans`, { waitUntil: "networkidle" });
  const all = await page.locator("tbody tr").count();
  sql("INSERT INTO vlan (name, number, config_name, infrastructureid, notes, private, created_at, updated_at) VALUES ('e2e-private', 4001, 'e2e-private', 1, '', 1, NOW(), NOW())");
  try {
    await page.reload({ waitUntil: "networkidle" });
    await page.locator("button", { hasText: "Private VLANs" }).first().click();
    await page.waitForURL(/private=1/, { timeout: 8000 });
    await page.locator("tbody tr", { hasText: "e2e-private" }).waitFor({ timeout: 8000 });
    await page.locator("tbody tr", { hasText: "Peering LAN 1" }).waitFor({ state: "hidden", timeout: 8000 });
    const n = await page.locator("tbody tr").count();
    if (n !== 1) throw new Error("private view shows " + n + " rows, all=" + all);
  } finally { sql("DELETE FROM vlan WHERE name='e2e-private'"); }
  await page.goto(`${base}/admin/interfaces`, { waitUntil: "networkidle" });
  const n = await page.locator("tbody tr, .space-y-1").count();
  await page.getByRole("button", { name: "Orphaned interfaces only" }).click();
  await page.waitForURL(/orphaned=1/, { timeout: 8000 });
  await page.getByRole("button", { name: "Showing orphaned interfaces" }).waitFor({ timeout: 8000 });
});

await step("user wizard URL opens the create dialog pre-selected", async () => {
  await page.goto(`${base}/admin/users/new/5`, { waitUntil: "networkidle" });
  await page.waitForURL(/create=1/, { timeout: 8000 });
  await dlg().waitFor({ timeout: 8000 });
  await dlg().getByLabel(/^Email/).fill("e2e-wizard@example.com");
  await dlg().getByRole("button", { name: "Continue" }).click();
  await page.waitForTimeout(1200);
  const v = await dlg().innerText();
  if (!v.includes("Imagine")) throw new Error("customer not preselected: " + v.slice(0, 300));
  await shot("crud8-03-user-wizard");
  await dlg().getByRole("button", { name: "Cancel" }).click();
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
