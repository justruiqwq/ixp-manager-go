// End-to-end UI check for the IXP Manager SPA against the Go backend on :8080.
// Usage: node e2e.mjs [baseUrl] [username] [password] [totpSecret]
import { chromium } from "playwright";
import { execSync } from "node:child_process";
import fs from "node:fs";

const base = process.argv[2] || "http://127.0.0.1:8080";
const username = process.argv[3] || "travis";
const password = process.argv[4] || "IXPmanager2026!";
const secret = process.argv[5] || "";
const secret2 = process.argv[6] || "";
const outDir = "/tmp/ixpm-e2e";
fs.mkdirSync(outDir, { recursive: true });

const totp = (s) => execSync(`go run ./internal/totp ${s}`).toString().trim();

const browser = await chromium.launch({ executablePath: "/usr/bin/google-chrome", args: ["--no-sandbox"] });
const page = await browser.newPage({ viewport: { width: 1366, height: 860 } });
const consoleErrors = [];
page.on("console", (m) => { if (m.type() === "error") consoleErrors.push(m.text()); });
page.on("pageerror", (e) => consoleErrors.push(String(e)));

const shot = async (name) => { await page.screenshot({ path: `${outDir}/${name}.png`, fullPage: false }); console.log("screenshot", name); };

await page.goto(`${base}/login`, { waitUntil: "networkidle" });
await shot("01-login");
await page.fill("#username", username);
await page.fill("#password", password);
await page.click("button[type=submit]");
await page.waitForTimeout(1200);
await shot("02-after-login");

// 2FA enrolment if requested.
if (await page.getByText("Set up two-factor authentication").count()) {
  console.log("2FA enrolment page shown");
  await page.waitForSelector("svg[aria-label='QR code']", { timeout: 10000 }).catch(() => {});
  const secretText = await page.locator("code").first().textContent().catch(() => "");
  console.log("secret shown:", secretText ? "yes" : "no");
  const s = secret || (secretText || "").replace(/\s/g, "");
  const code = totp(s);
  await page.locator("input[data-input-otp]").first().click();
  await page.keyboard.type(code);
  await page.waitForTimeout(300);
  await page.getByRole("button", { name: /Enable two-factor/ }).click();
  await page.waitForTimeout(1500);
  await shot("03-2fa-enabled");
} else if (await page.getByText(/Two-factor authentication( required)?/).count()) {
  console.log("2FA verification page shown");
  const code = totp(secret);
  await page.locator("input[data-input-otp]").first().click();
  await page.keyboard.type(code);
  await page.waitForTimeout(300);
  await page.getByRole("button", { name: /^Verify$/ }).click();
  await page.waitForTimeout(1200);
}

await page.waitForURL(/dashboard/, { timeout: 15000 });
await page.waitForTimeout(1200);
await shot("04-dashboard");

// Navigate the admin area.
for (const [path, name] of [["/admin/customers", "05-customers"], ["/admin/customers/5", "06-customer-detail"], ["/admin/routers", "07-routers"], ["/admin/switches", "08-switches"], ["/admin/vlans", "09-vlans"], ["/admin/users", "10-users"], ["/statistics", "11-statistics"]]) {
  await page.goto(base + path, { waitUntil: "networkidle" });
  await page.waitForTimeout(900);
  await shot(name);
}

// Toggle dark mode check (theme attr) for one page.
await page.emulateMedia({ colorScheme: "dark" });
await page.addInitScript(() => localStorage.setItem("ixpm-theme", "dark"));
await page.goto(base + "/admin/customers", { waitUntil: "networkidle" });
await page.waitForTimeout(600);
await shot("12-customers-dark");
await page.emulateMedia({ colorScheme: "light" });

// Customer (non-super) login in a fresh context.
const ctx2 = await browser.newContext({ viewport: { width: 1366, height: 860 } });
const p2 = await ctx2.newPage();
await p2.goto(`${base}/login`, { waitUntil: "networkidle" });
await p2.fill("#username", "imcustadmin");
await p2.fill("#password", password);
await p2.click("button[type=submit]");
await p2.waitForTimeout(1500);
await p2.screenshot({ path: `${outDir}/13-customer-after-login.png` });
if (await p2.getByText("Set up two-factor authentication").count()) {
  const st = await p2.locator("code").first().textContent().catch(() => "");
  const code = totp((st || "").replace(/\s/g, ""));
  await p2.locator("input[data-input-otp]").first().click();
  await p2.keyboard.type(code);
  await p2.waitForTimeout(300);
  await p2.getByRole("button", { name: /Enable two-factor/ }).click();
  await p2.waitForTimeout(1500);
} else if (await p2.getByText(/Two-factor authentication( required)?/).count()) {
  console.log("customer 2FA verification page shown");
  const code = totp(secret2);
  await p2.locator("input[data-input-otp]").first().click();
  await p2.keyboard.type(code);
  await p2.waitForTimeout(300);
  await p2.getByRole("button", { name: /^Verify$/ }).click();
  await p2.waitForTimeout(1500);
}
await p2.waitForURL(/dashboard/, { timeout: 15000 }).catch(() => {});
await p2.waitForTimeout(800);
await p2.screenshot({ path: `${outDir}/14-customer-dashboard.png` });
await p2.goto(`${base}/admin/customers`, { waitUntil: "networkidle" }).catch(() => {});
await p2.waitForTimeout(500);
console.log("customer on /admin/customers landed at:", p2.url());

console.log("console errors:", consoleErrors.length, JSON.stringify(consoleErrors.slice(0, 8), null, 1));
await browser.close();
