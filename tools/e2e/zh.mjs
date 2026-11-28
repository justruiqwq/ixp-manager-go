// Screenshots of the SPA in Chinese (ixpm-lang=zh) for a visual check.
import { chromium } from "playwright";
import { execSync } from "node:child_process";
const base = process.argv[2] || "http://127.0.0.1:8080";
const S = "55VA3EIKPPNRVV4YNCTQ7SIRAXGYIYAA", S2 = "CJ7QMKRFP5N5JO3ZQD2X5QUEZJHUTRKE";
const totp = (s) => execSync(`go run ./internal/totp ${s}`).toString().trim();
const out = "/tmp/ixpm-e2e";
const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
async function ctx() {
  const c = await browser.newContext({ viewport: { width: 1366, height: 860 } });
  await c.addInitScript(() => localStorage.setItem("ixpm-lang", "zh"));
  return c;
}
async function login(p, user, secret) {
  await p.goto(`${base}/login`, { waitUntil: "networkidle" });
  await p.screenshot({ path: `${out}/zh-00-login.png` });
  await p.fill("#username", user); await p.fill("#password", "IXPmanager2026!");
  await p.click("button[type=submit]"); await p.waitForTimeout(1200);
  if (await p.getByText(/双因素认证|Two-factor authentication( required)?/).count()) {
    await p.locator("input[data-input-otp]").first().click(); await p.keyboard.type(totp(secret));
    await p.waitForTimeout(300); await p.getByRole("button", { name: /^(验证|Verify)$/ }).click(); await p.waitForTimeout(1200);
  }
  await p.waitForURL(/dashboard/, { timeout: 15000 });
}
const page = await (await ctx()).newPage();
await login(page, "travis", S);
for (const [path, name] of [["/dashboard", "zh-01-dashboard"], ["/admin/customers", "zh-02-customers"], ["/admin/customers/2", "zh-03-customer"], ["/admin/customers/new", "zh-04-customer-new"], ["/admin/patch-panels", "zh-05-panels"], ["/admin/docstore", "zh-06-docstore"], ["/admin/docstorec", "zh-07-docstorec"], ["/looking-glass", "zh-08-lg"], ["/profile", "zh-09-profile"], ["/statistics", "zh-10-stats"], ["/admin/switches", "zh-11-switches"], ["/admin/routers", "zh-12-routers"], ["/admin/users", "zh-13-users"]]) {
  await page.goto(base + path, { waitUntil: "networkidle" }); await page.waitForTimeout(700);
  await page.screenshot({ path: `${out}/${name}.png` });
}
await page.goto(base + "/dashboard", { waitUntil: "networkidle" });
await page.locator("button").filter({ has: page.locator("svg.lucide-chevrons-up-down") }).first().click();
await page.waitForTimeout(400);
await page.screenshot({ path: `${out}/zh-14-menu.png` });
const p2 = await (await ctx()).newPage();
await login(p2, "imcustadmin", S2);
await p2.goto(base + "/docstorec", { waitUntil: "networkidle" }); await p2.waitForTimeout(600);
await p2.screenshot({ path: `${out}/zh-15-cust-docs.png` });
// leftover English detection: collect visible text nodes containing English words on key pages
const leftovers = [];
for (const path of ["/dashboard", "/admin/customers", "/admin/customers/2", "/admin/docstore", "/admin/patch-panels/ports", "/profile", "/statistics"]) {
  await page.goto(base + path, { waitUntil: "networkidle" }); await page.waitForTimeout(600);
  const texts = await page.evaluate(() => Array.from(document.querySelectorAll("main *")).filter((e) => e.children.length === 0 && e.textContent && /[A-Za-z]{4,}/.test(e.textContent) && !/^(AS|IXP|VLAN|SNMP|IPv4|IPv6|Gigabit|HEAnet|INEX|Imagine|PCH|SCIX|Route|Peering|Bird|ixp|http)/.test(e.textContent.trim())).map((e) => e.textContent.trim()).filter(Boolean));
  leftovers.push(path + ": " + [...new Set(texts)].slice(0, 25).join(" | "));
}
console.log(leftovers.join("\n"));
await browser.close();
