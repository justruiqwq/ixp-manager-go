// UI flow test: users (create via email check, edit, delete, add to customer),
// contacts, and the public forgot / reset password pages.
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
const step = async (name, fn) => { try { await fn(); console.log("ok   ", name, bad.length ? "SERVER ERRORS: " + bad.join(" | ") : ""); } catch (e) { console.log("FAIL ", name, String(e).split("\n").slice(0, 9).join("\n      ")); await shot("crud2-fail-" + name.replace(/\W+/g, "-")); } bad.length = 0; };
const sql = (q) => execSync(`mysql -uroot -N -e "${q}"`).toString().trim();
const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const sel = async (label, option) => { await page.getByLabel(new RegExp("^" + esc(label) + "\\s*\\*?$")).click(); await page.getByRole("option", { name: option, exact: true }).first().click(); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await page.getByRole("link", { name: /Forgot password/ }).first().waitFor({ timeout: 5000 });
await page.fill("#username", "travis"); await page.fill("#password", "IXPmanager2026!");
await page.click("button[type=submit]"); await page.waitForURL(/dashboard/, { timeout: 15000 });

await step("create user via dialog (email check step)", async () => {
  await page.goto(`${base}/admin/users`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New user/ }).click();
  await page.getByLabel(/^Email/).fill("flowuser@example.net");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByLabel(/^Username/).waitFor({ timeout: 5000 });
  await page.getByLabel(/^Username/).fill("flowuser");
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow User");
  await sel("Customer", /Imagine/);
  await sel("Privilege", "Customer User");
  await shot("crud2-01-user-form");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "flowuser" }).first().waitFor({ timeout: 8000 });
  if (!sql("SELECT COUNT(*) FROM ixp.user WHERE username='flowuser'").startsWith("1")) throw new Error("user not created");
  if (!sql("SELECT COUNT(*) FROM ixp.password_resets WHERE email='flowuser'").startsWith("1")) throw new Error("no reset token");
});

await step("existing email warning", async () => {
  await page.getByRole("button", { name: /New user/ }).click();
  await page.getByLabel(/^Email/).fill("joe@siep.com");
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByText("A user with this email already exists").waitFor({ timeout: 5000 });
  await shot("crud2-02-existing-email");
  await page.getByRole("button", { name: "Cancel" }).click();
});

await step("edit user", async () => {
  await page.locator("tbody tr", { hasText: "flowuser" }).first().getByRole("button", { name: "Edit" }).click();
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow User Renamed");
  await page.getByRole("button", { name: "Save" }).click();
  await page.locator("tbody tr", { hasText: "Flow User Renamed" }).first().waitFor({ timeout: 8000 });
});

await step("delete user", async () => {
  await page.locator("tbody tr", { hasText: "flowuser" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1000);
  if (sql("SELECT COUNT(*) FROM ixp.user WHERE username='flowuser'") !== "0") throw new Error("user still there");
});

await step("create + delete contact", async () => {
  await page.goto(`${base}/admin/contacts`, { waitUntil: "networkidle" });
  await page.getByRole("button", { name: /New contact/ }).click();
  await page.getByLabel(/^Name\s*\*?$/).fill("Flow Contact");
  await sel("Customer", /Imagine/);
  await page.getByLabel(/^Email/).fill("flowc@example.net");
  await page.getByLabel(/Technical/).click();
  await shot("crud2-03-contact-form");
  await page.getByRole("button", { name: "Create" }).click();
  await page.locator("tbody tr", { hasText: "Flow Contact" }).first().waitFor({ timeout: 8000 });
  const g = sql("SELECT GROUP_CONCAT(contact_group_id) FROM ixp.contact_to_group WHERE contact_id=(SELECT id FROM ixp.contact WHERE name='Flow Contact')");
  if (g !== "2") throw new Error("group not assigned: " + g);
  await page.locator("tbody tr", { hasText: "Flow Contact" }).first().getByRole("button", { name: "Delete" }).click();
  await page.waitForTimeout(1000);
  if (sql("SELECT COUNT(*) FROM ixp.contact WHERE name='Flow Contact'") !== "0") throw new Error("contact still there");
});

await step("customer detail: add existing user to customer and remove", async () => {
  await page.goto(`${base}/admin/customers/5`, { waitUntil: "networkidle" });
  await page.getByRole("tab", { name: /Users/ }).click();
  await page.getByRole("button", { name: "Add existing user" }).click();
  await page.locator("#uc-user").fill("hecu");
  await page.waitForTimeout(1200);
  await page.locator("#uc-users option").first().waitFor({ state: "attached", timeout: 5000 });
  const id = await page.locator("#uc-users option").first().getAttribute("value");
  await page.locator("#uc-user").fill(id);
  await sel("Privilege", "Customer User");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.waitForTimeout(1500);
  const n = sql("SELECT COUNT(*) FROM ixp.customer_to_users WHERE customer_id=5 AND user_id=" + id);
  if (n !== "1") throw new Error("membership not created");
  await page.locator("tbody tr", { hasText: "hecustuser" }).first().getByRole("button", { name: "Remove from customer" }).click();
  await page.waitForTimeout(1200);
  if (sql("SELECT COUNT(*) FROM ixp.customer_to_users WHERE customer_id=5 AND user_id=" + id) !== "0") throw new Error("membership not removed");
});

await step("forgot password page + invalid reset token page", async () => {
  const p2 = await (await browser.newContext({ viewport: { width: 1366, height: 900 } })).newPage();
  await p2.goto(`${base}/password/forgot`, { waitUntil: "networkidle" });
  await p2.fill("#fp-username", "imcustuser");
  await p2.getByRole("button", { name: "Send reset link" }).click();
  await p2.waitForURL(/\/login/, { timeout: 8000 });
  await p2.goto(`${base}/password/reset/bogus?username=imcustuser`, { waitUntil: "networkidle" });
  await p2.getByText("This password reset token is invalid.").waitFor({ timeout: 8000 });
  await shot("crud2-04-reset-invalid");
  await p2.context().close();
});
console.log("server errors:", bad.length ? bad : "none");
await browser.close();
