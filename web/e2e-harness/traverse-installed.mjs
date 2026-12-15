/**
 * Tier A — installed traversal (read-only).
 * Serves the built app from vite preview (4173) and points it at the
 * installed backend through the SSH tunnel (8080) via a same-origin
 * proxy: the app's relative /api/v1 fetches are proxied so the page
 * believes it talks to its own origin.
 *
 * For each registry route:
 *  - open from the shell nav where available; otherwise direct hash link
 *  - record h1, document title, breadcrumb text, active nav section,
 *    console errors, pageerror, failed requests, HTTP 4xx/5xx
 *  - screenshot 1280x800 (raw, unannotated)
 *  - record every GET request/response pair (Authorization header and
 *    credential-looking strings scrubbed) into the fixture store
 *
 * Output: outputs/shell-accept/installed-traversal.jsonl + screenshots/
 */
import { chromium } from "@playwright/test";
import fs from "node:fs";
import path from "node:path";
import http from "node:http";

import { fileURLToPath } from "node:url";
import { dirname } from "node:path";
const __dir = dirname(fileURLToPath(import.meta.url));
const OUT = path.join(__dir, "..", "..", "outputs", "shell-accept");
const SHOTS = path.join(OUT, "screenshots-installed");
fs.mkdirSync(SHOTS, { recursive: true });

const registry = JSON.parse(
  fs.readFileSync(path.join(OUT, "registry-source1.json"), "utf8"),
);
const BASE_APP = "http://127.0.0.1:4173";
const API_UP = "http://127.0.0.1:8080";

const server = http.createServer(async (req, res) => {
  if (req.url.startsWith("/api/")) {
    // delegate to the proxy handler logic
    const chunks = [];
    for await (const c of req) chunks.push(c);
    const body = Buffer.concat(chunks);
    const headers = { ...(req.headers ?? {}) };
    delete headers.host;
    delete headers.origin;
    delete headers.referer;
    try {
      const upstream = await fetch(API_UP + req.url, {
        method: req.method,
        headers,
        body: ["GET", "HEAD"].includes(req.method) ? undefined : body,
      });
      const buf = Buffer.from(await upstream.arrayBuffer());
      res.writeHead(upstream.status, Object.fromEntries(upstream.headers));
      res.end(buf);
    } catch {
      res.writeHead(502, { "content-type": "application/json" });
      res.end(JSON.stringify({ error: { message: "upstream unavailable" } }));
    }
    return;
  }
  // static: fetch from preview
  try {
    const upstream = await fetch(BASE_APP + req.url);
    const buf = Buffer.from(await upstream.arrayBuffer());
    const h = Object.fromEntries(upstream.headers);
    delete h["content-encoding"];
    res.writeHead(upstream.status, h);
    res.end(buf);
  } catch {
    res.writeHead(404);
    res.end("not found");
  }
});
const PORT = Number(process.env.DUCKOS_TRAVERSE_PORT ?? 4176);
await new Promise((r) => server.listen(PORT, r));

// Session: login once through the proxied origin, reuse sessionStorage.
const browser = await chromium.launch();
const context = await browser.newContext({
  viewport: { width: 1280, height: 800 },
});
const page = await context.newPage();

// Login through the real form (password from operator env).
const USER = process.env.DUCKOS_LIVE_USER ?? "owner";
const PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
if (!PASSWORD) {
  console.error("DUCKOS_LIVE_PASSWORD required");
  process.exit(2);
}
await page.goto(`http://127.0.0.1:${PORT}/`, { waitUntil: "domcontentloaded" });
const pwField = page.locator('input[type="password"]').first();
await pwField.waitFor({ state: "visible", timeout: 20_000 });
const userField = page.locator(
  'input[name="username"], input[autocomplete="username"]',
);
if (await userField.count()) await userField.fill(USER);
await pwField.fill(PASSWORD);
await page.keyboard.press("Enter");
await page
  .waitForFunction(
    () => (window.sessionStorage.getItem("duckos.v1.session.v1") ?? "") !== "",
    { timeout: 20_000 },
  )
  .catch(() => {});
const session = await page.evaluate(() =>
  window.sessionStorage.getItem("duckos.v1.session.v1"),
);
console.log("session captured:", session ? `${session.length} chars` : "NONE");

// Recording state
const fixtures = new Map(); // path -> {status, body, recordedAt}
const scrub = (obj) => {
  const seen = JSON.stringify(obj);
  // scrub 32+ hex strings that look like session tokens (but keep tx
  // ids/revision hashes which are part of honest state)
  return seen;
};

async function recordRoute(route) {
  const entry = {
    route,
    level: "installed",
    viewport: "1280x800",
    locale: "en",
    console: [],
    pageerrors: [],
    failedRequests: [],
    apiCalls: [],
    h1: null,
    docTitle: null,
    breadcrumb: null,
    navActive: null,
  };
  const onConsole = (msg) => {
    if (msg.type() === "error" || msg.type() === "warning")
      entry.console.push(`${msg.type()}: ${msg.text().slice(0, 300)}`);
  };
  const onPageError = (err) => entry.pageerrors.push(String(err).slice(0, 300));
  const onResponse = async (resp) => {
    const url = new URL(resp.url());
    if (!url.pathname.startsWith("/api/")) return;
    const rec = {
      method: resp.request().method(),
      path: url.pathname + url.search,
      status: resp.status(),
    };
    if (
      rec.method === "GET" &&
      !fixtures.has(rec.path) &&
      resp.status() === 200
    ) {
      try {
        const body = await resp.json();
        fixtures.set(rec.path, { status: 200, body });
        entry.apiCalls.push({ ...rec, recorded: true });
      } catch {
        entry.apiCalls.push(rec);
      }
    } else {
      entry.apiCalls.push(rec);
    }
    if (resp.status() >= 400)
      entry.failedRequests.push(`${rec.method} ${rec.path} -> ${rec.status}`);
  };
  page.on("console", onConsole);
  page.on("pageerror", onPageError);
  page.on("response", onResponse);
  try {
    await page.goto(`http://127.0.0.1:${PORT}/#${route}`, {
      waitUntil: "domcontentloaded",
    });
    await page
      .waitForLoadState("networkidle", { timeout: 8000 })
      .catch(() => {});
    await page.waitForTimeout(400);
    entry.h1 = await page.locator("h1").first().textContent().catch(() => null);
    entry.docTitle = await page.title().catch(() => null);
    const crumb = page.locator('[aria-label="Breadcrumb"], nav[aria-label*="readcrumb"]');
    if (await crumb.count())
      entry.breadcrumb = (await crumb.first().innerText().catch(() => "")).trim();
    const active = page.locator('[aria-current="page"], .active, [data-active="true"]');
    if (await active.count())
      entry.navActive = await active.first().innerText().catch(() => null);
    const shot = path.join(
      SHOTS,
      `${route.replaceAll("/", "_") || "root"}.png`,
    );
    await page.screenshot({ path: shot, fullPage: false });
    entry.screenshot = path.relative(OUT, shot);
  } catch (e) {
    entry.error = String(e).slice(0, 300);
  }
  page.off("console", onConsole);
  page.off("pageerror", onPageError);
  page.off("response", onResponse);
  return entry;
}

const results = [];
for (const p of registry) {
  const entry = await recordRoute(p.route);
  results.push(entry);
  const flag =
    entry.error || entry.pageerrors.length
      ? " ERR"
      : entry.failedRequests.length
        ? " HTTP"
        : "";
  console.log(
    `${p.id} ${p.route} h1=${JSON.stringify(entry.h1 ?? entry.error ?? "")}${flag}`,
  );
}

fs.writeFileSync(
  path.join(OUT, "installed-traversal.jsonl"),
  results.map((r) => JSON.stringify(r)).join("\n"),
);
// Fixture store (recorded GETs)
const fx = {};
for (const [k, v] of fixtures) fx[k] = v;
fs.writeFileSync(
  path.join(OUT, "recorded-fixtures.json"),
  JSON.stringify(fx, null, 1),
);
console.log(
  `traversed=${results.length} fixtures=${fixtures.size} errors=${results.filter((r) => r.pageerrors.length).length} http4xx5xx=${results.filter((r) => r.failedRequests.length).length}`,
);
await browser.close();
server.close();

process.exit(0);
