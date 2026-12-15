import { chromium } from "playwright";
const BASE = "http://127.0.0.1:8080";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
const pwField = page.locator('input[type="password"]').first();
await pwField.waitFor({ state: "visible", timeout: 15000 });
const uf = page.locator('input[name="username"], input[autocomplete="username"]').first();
if (await uf.count()) await uf.fill("owner");
await pwField.fill(process.env.PW);
await page.keyboard.press("Enter");
await page.waitForLoadState("networkidle", { timeout: 15000 }).catch(() => {});
for (const route of ["/tunnels/wireguard", "/tunnels/wireguard/peers", "/network/vxlan", "/network/vlans", "/dhcp/scopes", "/firewall/rules", "/routing/routes"]) {
  await page.goto(BASE + "/#" + route, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(1200);
  const h1 = await page.locator("h1").first().textContent().catch(() => "no-h1");
  const buttons = await page.locator("main button").allTextContents();
  const uniq = [...new Set(buttons.map(b => b.trim()).filter(b => b && b.length < 30))].slice(0, 12);
  console.log(route, "| h1:", (h1 || "").slice(0, 30), "| buttons:", JSON.stringify(uniq));
}
await browser.close();
