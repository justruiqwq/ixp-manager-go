import { chromium } from "playwright";
import { execSync } from "node:child_process";
const base = process.argv[2] || "http://127.0.0.1:8080";
const S = "55VA3EIKPPNRVV4YNCTQ7SIRAXGYIYAA", S2 = "CJ7QMKRFP5N5JO3ZQD2X5QUEZJHUTRKE";
const totp = (s) => execSync(`go run ./internal/totp ${s}`).toString().trim();
const out = "/tmp/ixpm-e2e";
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const ctx = await browser.newContext({ viewport: { width: 1366, height: 900 } });
const page = await ctx.newPage();
const bad = [];
page.on("response", (r) => { if (r.status() >= 400) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); });
page.on("pageerror", (e) => bad.push("PAGEERROR " + e));
page.on("console", (m) => { if (m.type() === "error") bad.push("CONSOLE " + m.text()); });
async function login(p, user, secret) {
  await p.goto(`${base}/login`, { waitUntil: "networkidle" });
  await p.fill("#username", user); await p.fill("#password", "IXPmanager2026!");
  await p.click("button[type=submit]"); await p.waitForTimeout(1200);
  if (await p.getByText(/Two-factor authentication( required)?/).count()) {
    await p.locator("input[data-input-otp]").first().click(); await p.keyboard.type(totp(secret));
    await p.waitForTimeout(300); await p.getByRole("button", { name: /^Verify$/ }).click(); await p.waitForTimeout(1200);
  }
  await p.waitForURL(/dashboard/, { timeout: 15000 });
}
await login(page, "travis", S);
for (const [path, name] of [["/admin/docstore", "n01-admin-docstore"], ["/admin/docstore?dir=1", "n02-admin-docstore-dir"], ["/admin/docstorec", "n03-docstorec"], ["/admin/docstorec/5", "n04-docstorec-cust"], ["/docstore", "n05-docstore"], ["/docstore?dir=1", "n06-docstore-dir"], ["/admin/patch-panels", "n07-patch-panels"], ["/admin/patch-panels/ports", "n08-ppp-ports"], ["/admin/customers/new", "n09-customer-new"], [/^\// && "/admin/customers/2/edit", "n10-customer-edit"], ["/admin/customers/2/billing", "n11-customer-billing"], ["/admin/customers", "n12-customers"]]) {
  bad.length = 0;
  await page.goto(base + path, { waitUntil: "networkidle" }); await page.waitForTimeout(900);
  await page.screenshot({ path: `${out}/${name}.png` });
  console.log(name, "errors:", bad.length ? bad : "none");
}
// Customer user pages.
const ctx2 = await browser.newContext({ viewport: { width: 1366, height: 900 } });
const p2 = await ctx2.newPage();
p2.on("response", (r) => { if (r.status() >= 400) bad.push(`${r.status()} ${r.request().method()} ${r.url()}`); });
await login(p2, "imcustadmin", S2);
for (const [path, name] of [["/docstorec", "n13-cust-docstorec"], ["/docstore", "n14-cust-docstore"]]) {
  bad.length = 0;
  await p2.goto(base + path, { waitUntil: "networkidle" }); await p2.waitForTimeout(900);
  await p2.screenshot({ path: `${out}/${name}.png` });
  console.log(name, "errors:", bad.length ? bad : "none");
}
await browser.close();
