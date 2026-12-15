import { chromium } from "playwright";
const BASE = "http://127.0.0.1:8080";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
const pwField = page.locator('input[type="password"]').first();
await pwField.waitFor({ state: "visible", timeout: 15000 });
const uf = page.locator('input[name="username"], input[autocomplete="username"]').first();
if (await uf.count()) await uf.fill("owner");
await pwField.fill(process.env.PW);
await page.keyboard.press("Enter");
await page.waitForLoadState("networkidle", { timeout: 15000 }).catch(() => {});
await page.goto(BASE + "/#/tunnels/wireguard/peers", { waitUntil: "domcontentloaded" });
await page.waitForTimeout(3000);
// Dump the minimal ancestor chain of the first Edit button
const chain = await page.evaluate(() => {
  const btns = [...document.querySelectorAll('main button')].filter(b => b.textContent.trim() === "Edit");
  if (!btns.length) {
    const all = [...document.querySelectorAll("main button")].map(b => b.textContent.trim());
    return "no Edit; buttons=" + JSON.stringify([...new Set(all)].slice(0, 12));
  }
  const out = [];
  let el = btns[0];
  for (let i = 0; i < 6 && el && el.tagName !== "MAIN"; i++) {
    out.push(el.tagName + "." + (el.className || "").toString().slice(0, 40) + " text:" + (el.textContent || "").trim().slice(0, 50));
    el = el.parentElement;
  }
  return out;
});
console.log(JSON.stringify(chain, null, 1));
await browser.close();
