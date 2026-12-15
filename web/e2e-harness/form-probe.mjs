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

const probe = async (route, clickLabel) => {
  await page.goto(BASE + "/#" + route, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(1500);
  const btn = page.locator("main button", { hasText: clickLabel }).first();
  if (!(await btn.count())) { console.log(route, "no", clickLabel); return; }
  await btn.click();
  await page.waitForTimeout(1200);
  const inputs = await page.locator("main input, main select, main textarea").all();
  const fields = [];
  for (const i of inputs.slice(0, 14)) {
    const ph = await i.getAttribute("placeholder").catch(() => null);
    const nm = await i.getAttribute("name").catch(() => null);
    const al = await i.getAttribute("aria-label").catch(() => null);
    const tag = await i.evaluate(el => el.tagName + (el.type ? ":" + el.type : ""));
    fields.push(tag + "|" + (nm ?? "") + "|" + (al ?? "") + "|" + (ph ?? ""));
  }
  console.log("==", route, clickLabel, "==");
  fields.forEach(f => console.log("  ", f));
  const dlgButtons = await page.locator("main button").allTextContents();
  console.log("  dialog buttons:", JSON.stringify([...new Set(dlgButtons.map(b => b.trim()))].slice(0, 10)));
};;
await probe("/tunnels/wireguard/peers", "Create");
await probe("/dhcp/scopes", "Create");
await browser.close();
