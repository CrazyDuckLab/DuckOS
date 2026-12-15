/**
 * Tier B — fixture stand with a working login.
 * auth/* is proxied to the real backend (through the tunnel); every
 * other /api path is answered from the recorded fixtures (miss -> 503).
 * Then the broken-route list is replayed and the error-boundary
 * exception text captured (the boundary logs via console.error).
 */
import { chromium } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import http from "node:http";
import { fileURLToPath } from "node:url";
import { dirname } from "node:path";

const __dir = dirname(fileURLToPath(import.meta.url));
const OUT = path.join(__dir, "..", "..", "outputs", "shell-accept");
const BASE_APP = "http://127.0.0.1:4173";
const API_UP = process.env.DUCKOS_API_UP ?? "http://127.0.0.1:8080";
const PORT = 4179;

const fixtures = JSON.parse(
  fs.readFileSync(path.join(OUT, "recorded-fixtures.json"), "utf8"),
);
const traversal = fs
  .readFileSync(path.join(OUT, "installed-traversal.jsonl"), "utf8")
  .split("\n")
  .filter(Boolean)
  .map((l) => JSON.parse(l));
const broken = traversal.filter((r) => !(r.h1 ?? "").trim()).map((r) => r.route);

const server = http.createServer(async (req, res) => {
  const url = new URL(req.url, "http://x");
  if (req.url.startsWith("/api/")) {
    const chunks = [];
    for await (const c of req) chunks.push(c);
    const headers = { ...(req.headers ?? {}) };
    delete headers.host;
    delete headers.origin;
    delete headers.referer;
    if (url.pathname.startsWith("/api/v1/auth/")) {
      const u = await fetch(API_UP + req.url, {
        method: req.method,
        headers,
        body: ["GET", "HEAD"].includes(req.method)
          ? undefined
          : Buffer.concat(chunks),
      });
      const buf = Buffer.from(await u.arrayBuffer());
      const h = Object.fromEntries(u.headers);
      delete h["content-encoding"];
      res.writeHead(u.status, h);
      res.end(buf);
      return;
    }
    const hit = fixtures[url.pathname + url.search] ?? fixtures[url.pathname];
    if (hit) {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify(hit.body));
      return;
    }
    res.writeHead(503, { "content-type": "application/json" });
    res.end(
      JSON.stringify({
        error: {
          category: "agent_unavailable",
          code: "agent_unavailable",
          message: "fixture missing",
        },
      }),
    );
    return;
  }
  try {
    const u = await fetch(BASE_APP + req.url);
    const buf = Buffer.from(await u.arrayBuffer());
    const h = Object.fromEntries(u.headers);
    delete h["content-encoding"];
    res.writeHead(u.status, h);
    res.end(buf);
  } catch {
    res.writeHead(404);
    res.end("nf");
  }
});
await new Promise((r) => server.listen(PORT, r));

const browser = await chromium.launch();
const page = await (
  await browser.newContext({ viewport: { width: 1280, height: 800 } })
).newPage();

const shellErrors = [];
page.on("console", (m) => {
  const t = m.text();
  if (m.type() === "error") shellErrors.push(`${t.slice(0, 400)}`);
});
page.on("pageerror", (e) =>
  shellErrors.push("PAGEERROR " + String(e).slice(0, 500)),
);

await page.goto(`http://127.0.0.1:${PORT}/`, { waitUntil: "domcontentloaded" });
await page
  .locator('input[type="password"]')
  .first()
  .waitFor({ state: "visible", timeout: 15_000 });
const uf = page.locator('input[name="username"], input[autocomplete="username"]');
if (await uf.count()) await uf.first().fill(process.env.DUCKOS_LIVE_USER ?? "owner");
await page.locator('input[type="password"]').first().fill(process.env.DUCKOS_LIVE_PASSWORD);
await page.locator("button", { hasText: /open workspace/i }).first().click();
await page.waitForFunction(
  () => (window.sessionStorage.getItem("duckos.v1.session.v1") ?? "") !== "",
  {},
  { timeout: 20_000 },
);
await page.waitForTimeout(2000);
console.log(
  "logged in, h1:",
  await page.locator("h1").first().textContent().catch(() => null),
);

const results = [];
for (const route of broken) {
  shellErrors.length = 0;
  await page.goto(`http://127.0.0.1:${PORT}/#${route}`, {
    waitUntil: "domcontentloaded",
  });
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForTimeout(900);
  const boundary = await page
    .locator("text=The dashboard hit an unexpected error")
    .count();
  const h1 = await page.locator("h1").first().textContent({ timeout: 2000 }).catch(() => null);
  results.push({
    route,
    boundary: boundary > 0,
    h1: (h1 ?? "").trim(),
    errors: [...shellErrors],
  });
  console.log(
    route,
    boundary > 0
      ? `BOUNDARY ${shellErrors[0] ? shellErrors[0].slice(22, 320) : "(no log)"}`
      : `h1=${JSON.stringify((h1 ?? "").trim().slice(0, 40))}`,
  );
}
fs.writeFileSync(
  path.join(OUT, "boundary-repro.jsonl"),
  results.map((r) => JSON.stringify(r)).join("\n"),
);
console.log(
  "broken:",
  broken.length,
  "boundary:",
  results.filter((r) => r.boundary).length,
);
await browser.close();
server.close();
process.exit(0);
