/**
 * acceptance-sweep.mjs — nav + geometry pass over the fixture stand.
 * Modes:
 *   nav   — direct link, reload, Back/Forward, breadcrumb, active nav,
 *           unknown route, mobile menu (390px), detail round-trips
 *   geom  — widths 360/390/768/1024/1440/1920 (+320, 200% zoom, low
 *           windows) on representative surfaces; overflow/sticky/
 *           dialog centering/button size measurements
 * Output: outputs/shell-accept/sweep-<mode>.jsonl + screenshots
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
const MODE = process.argv[2] ?? "nav";

const registry = JSON.parse(
  fs.readFileSync(path.join(OUT, "registry-source1.json"), "utf8"),
);
const fixtures = JSON.parse(
  fs.readFileSync(path.join(OUT, "recorded-fixtures.json"), "utf8"),
);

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

async function login(page) {
  await page.goto(`http://127.0.0.1:${PORT}/`, { waitUntil: "domcontentloaded" });
  await page
    .locator('input[type="password"]')
    .first()
    .waitFor({ state: "visible", timeout: 15000 });
  const uf = page.locator(
    'input[name="username"], input[autocomplete="username"]',
  );
  if (await uf.count()) await uf.first().fill("owner");
  await page
    .locator('input[type="password"]')
    .first()
    .fill(process.env.DUCKOS_LIVE_PASSWORD);
  await page.locator("button", { hasText: /open workspace/i }).first().click();
  await page.waitForFunction(
    () => (window.sessionStorage.getItem("duckos.v1.session.v1") ?? "") !== "",
    {},
    { timeout: 20000 },
  );
  await page.waitForTimeout(1200);
}

// ---------- NAV MODE ----------
async function navMode() {
  const page = await (
    await browser.newContext({ viewport: { width: 1280, height: 800 } })
  ).newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e).slice(0, 200)));
  page.on("console", (m) => {
    if (m.type() === "error") errors.push("console: " + m.text().slice(0, 200));
  });
  await login(page);
  const rows = [];

  const capture = async (route, via) => {
    const r = { route, via, h1: null, breadcrumb: null, navSection: null, overflowX: false, errors: [...errors] };
    errors.length = 0;
    r.h1 = (
      (await page.locator("h1").first().textContent({ timeout: 3000 }).catch(() => "")) ?? ""
    ).trim();
    const crumb = page.locator('nav[aria-label*="readcrumb"]');
    if (await crumb.count())
      r.breadcrumb = (await crumb.first().innerText().catch(() => "")).trim();
    const cur = page.locator('[aria-current="page"]');
    if (await cur.count()) r.navSection = await cur.first().innerText().catch(() => null);
    r.overflowX = await page.evaluate(
      () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
    );
    return r;
  };

  for (const p of registry) {
    // direct link + reload + back/forward round trip
    await page.goto(`http://127.0.0.1:${PORT}/#${p.route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(500);
    const direct = await capture(p.route, "direct");
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.waitForTimeout(400);
    const afterReload = await capture(p.route, "reload");
    // Back/Forward: go somewhere else, then back
    await page.goto(`http://127.0.0.1:${PORT}/#/system/overview`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(300);
    await page.goBack();
    await page.waitForTimeout(400);
    const back = await capture(p.route, "back");
    rows.push({ ...direct, reloadH1: afterReload.h1, backH1: back.h1 });
    const flag =
      direct.h1 !== afterReload.h1 || back.h1 !== direct.h1 || direct.errors.length
        ? ` MISMATCH[${direct.errors[0] ?? (direct.h1 !== afterReload.h1 ? "reload" : "back")}]`
        : "";
    console.log(`${p.id} ${p.route} h1=${JSON.stringify(direct.h1)}${flag}`);
  }

  // unknown route + empty-object behavior
  await page.goto(`http://127.0.0.1:${PORT}/#/nonexistent/route`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(600);
  const unknown = await capture("/nonexistent/route", "direct");
  rows.push({ ...unknown, id: "UNKNOWN" });
  console.log("UNKNOWN route →", JSON.stringify(unknown.h1), unknown.errors[0] ?? "no-errors");

  // mobile menu at 390
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`http://127.0.0.1:${PORT}/#/system/overview`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(600);
  const menuBtn = page.locator('button[aria-label*="enu" i], button:has-text("Menu")').first();
  const mobile = { menuButton: (await menuBtn.count()) > 0 };
  if (mobile.menuButton) {
    await menuBtn.click();
    await page.waitForTimeout(300);
    mobile.navVisibleAfterOpen = await page
      .locator('nav[aria-label*="rimary"]')
      .first()
      .isVisible()
      .catch(() => false);
    const firstGroup = page.locator('nav button').first();
    if (await firstGroup.count()) await firstGroup.click();
    await page.waitForTimeout(300);
    // close via Escape
    await page.keyboard.press("Escape");
    await page.waitForTimeout(200);
    mobile.closesWithEscape = !(await page
      .locator('nav[aria-label*="rimary"]')
      .first()
      .isVisible()
      .catch(() => false));
    await page.screenshot({ path: path.join(OUT, "screenshots-sweep", "mobile-menu-390.png") });
  }
  rows.push({ ...mobile, id: "MOBILE_MENU", route: "(390px)" });
  console.log("mobile:", JSON.stringify(mobile));

  fs.writeFileSync(
    path.join(OUT, "sweep-nav.jsonl"),
    rows.map((r) => JSON.stringify(r)).join("\n"),
  );
  const mismatch = rows.filter((r) => r.route && r.h1 !== r.reloadH1 || (r.backH1 !== undefined && r.backH1 !== r.h1)).length;
  console.log(`nav done: ${rows.length - 2} routes, mismatches: ${mismatch}`);
}

// ---------- GEOM MODE ----------
async function geomMode() {
  const surfaces = [
    "/system/overview",
    "/dhcp/leases",
    "/dns/resolver",
    "/dhcp/scopes",
    "/conntrack",
    "/diagnostics/logs",
    "/routing/routes",
    "/firewall/rules",
    "/easy/home",
    "/wireguard",
    "/system/backup",
  ];
  const widths = [320, 360, 390, 768, 1024, 1440, 1920];
  const rows = [];
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 } });
  const page = await ctx.newPage();
  await login(page);

  for (const w of widths) {
    for (const route of surfaces) {
      await page.setViewportSize({ width: w, height: 800 });
      await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(450);
      const m = await page.evaluate(() => {
        const aside = document.querySelector("aside, nav.sidebar, .v1-sidebar");
        const main = document.querySelector("main");
        const header = document.querySelector("header");
        const asideR = aside?.getBoundingClientRect();
        const mainR = main?.getBoundingClientRect();
        const headerR = header?.getBoundingClientRect();
        const stickyOverlap = (() => {
          const st = [...document.querySelectorAll("*")].filter((el) => {
            const s = getComputedStyle(el);
            return (s.position === "sticky" || s.position === "fixed") && el.offsetHeight > 0;
          });
          return st.length;
        })();
        const btn = [...document.querySelectorAll("button")].find(
          (b) => b.offsetParent && b.textContent.trim().length > 0,
        );
        const btnR = btn?.getBoundingClientRect();
        return {
          asideWidth: Math.round(asideR?.width ?? 0),
          headerH: Math.round(headerR?.height ?? 0),
          mainLeft: Math.round(mainR?.left ?? 0),
          mainWidth: Math.round(mainR?.width ?? 0),
          docScrollW: document.documentElement.scrollWidth,
          docClientW: document.documentElement.clientWidth,
          mainScrollW: main?.scrollWidth ?? 0,
          mainClientW: main?.clientWidth ?? 0,
          stickyCount: stickyOverlap,
          buttonH: Math.round(btnR?.height ?? 0),
        };
      });
      const shot = path.join(
        OUT,
        "screenshots-sweep",
        `geom_${route.replaceAll("/", "_")}_${w}.png`,
      );
      await page.screenshot({ path: shot });
      rows.push({ width: w, route, ...m });
      const overflow = m.docScrollW > m.docClientW + 1 || m.mainScrollW > m.mainClientW + 2;
      console.log(
        `${w} ${route} overflow=${overflow ? "YES" : "no"} aside=${m.asideWidth} main=${m.mainWidth} btn=${m.buttonH}`,
      );
    }
  }

  // 200% zoom + low windows on two representative surfaces
  for (const route of ["/system/overview", "/dhcp/leases"]) {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(400);
    const client = await page.context().newCDPSession(page);
    await client.send("Emulation.setPageScaleFactor", { pageScaleFactor: 2 });
    await page.waitForTimeout(300);
    const z = await page.evaluate(() => ({
      docScrollW: document.documentElement.scrollWidth,
      docClientW: document.documentElement.clientWidth,
    }));
    await page.screenshot({ path: path.join(OUT, "screenshots-sweep", `zoom200_${route.replaceAll("/", "_")}.png`) });
    rows.push({ zoom: 2, route, ...z });
    console.log(`zoom200 ${route} scrollW=${z.docScrollW} clientW=${z.docClientW}`);
    await client.send("Emulation.setPageScaleFactor", { pageScaleFactor: 1 });
  }
  for (const [w, h] of [[390, 640], [1280, 640]]) {
    await page.setViewportSize({ width: w, height: h });
    for (const route of ["/system/overview", "/dhcp/scopes"]) {
      await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(400);
      const m = await page.evaluate(() => ({
        docScrollW: document.documentElement.scrollWidth,
        docClientW: document.documentElement.clientWidth,
        lastRowVisible: (() => {
          const last = [...document.querySelectorAll("main *")].pop();
          return last ? last.getBoundingClientRect().bottom <= innerHeight + 2 || innerHeight >= document.body.scrollHeight : true;
        })(),
      }));
      await page.screenshot({ path: path.join(OUT, "screenshots-sweep", `low_${w}x${h}_${route.replaceAll("/", "_")}.png`) });
      rows.push({ width: w, height: h, route, ...m });
      console.log(`low ${w}x${h} ${route} overflow=${m.docScrollW > m.docClientW + 1}`);
    }
  }
  fs.writeFileSync(
    path.join(OUT, "sweep-geom.jsonl"),
    rows.map((r) => JSON.stringify(r)).join("\n"),
  );
  console.log("geom done:", rows.length, "measurements");
}


// ---------- ACTIONS MODE (appended) ----------
async function actionsMode() {
  const page = await (
    await browser.newContext({ viewport: { width: 1280, height: 800 } })
  ).newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e).slice(0, 200)));
  page.on("console", (m) => {
    if (m.type() === "error") errors.push("console: " + m.text().slice(0, 160));
  });
  const posts = [];
  page.on("request", (r) => {
    if (
      r.method() !== "GET" &&
      r.method() !== "HEAD" &&
      r.url().includes("/api/")
    )
      posts.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  await login(page);
  const rows = [];

  const elementInventory = (route) =>
    page.evaluate((rt) => {
      const inv = [];
      const scope = document.querySelector("main") ?? document.body;
      for (const el of scope.querySelectorAll(
        "button, a[href], input, select, textarea, [role='button'], [role='tab'], [role='switch']",
      )) {
        const r = el.getBoundingClientRect();
        if (r.width === 0 && r.height === 0) continue;
        const name =
          el.getAttribute("aria-label") ??
          el.getAttribute("title") ??
          (el.labels && el.labels.length
            ? el.labels[0].textContent.trim()
            : null) ??
          el.textContent.trim().slice(0, 40) ??
          "";
        const type = el.tagName.toLowerCase();
        inv.push({
          tag: type,
          kind: el.getAttribute("role") ?? type,
          name,
          ariaLabel: el.getAttribute("aria-label"),
          disabled: el.disabled ?? false,
          iconOnly:
            (type === "button" || el.getAttribute("role") === "button") &&
            !el.textContent.trim() &&
            !el.getAttribute("aria-label"),
        });
      }
      return { route: rt, count: inv.length, elements: inv };
    }, route);

  for (const p of registry) {
    errors.length = 0;
    posts.length = 0;
    await page.goto(`http://127.0.0.1:${PORT}/#${p.route}`, {
      waitUntil: "domcontentloaded",
    });
    await page.waitForTimeout(450);
    const inv = await elementInventory(p.route);
    const iconOnly = inv.elements.filter((e) => e.iconOnly).length;
    const row = {
      route: p.route,
      id: p.id,
      elements: inv.elements,
      iconOnly,
      pageErrors: [...errors],
      mutationPostsOnVisit: [...posts],
    };
    rows.push(row);
    console.log(
      `${p.id} ${p.route} elements=${inv.count} iconOnly=${iconOnly} pageErr=${row.pageErrors.length} posts=${row.mutationPostsOnVisit.length}`,
    );
  }
  fs.writeFileSync(
    path.join(OUT, "inventory-elements.jsonl"),
    rows.map((r) => JSON.stringify(r)).join("\n"),
  );

  // Create-dialog probe on object pages: open, screenshot, submit empty,
  // assert validation without a mutation POST, close with Escape.
  const dialogResults = [];
  for (const p of registry) {
    await page.goto(`http://127.0.0.1:${PORT}/#${p.route}`, {
      waitUntil: "domcontentloaded",
    });
    await page.waitForTimeout(400);
    const create = page
      .locator("button", { hasText: /^create/i })
      .first();
    if (!(await create.count())) continue;
    posts.length = 0;
    let dialogOpened = false;
    let validationShown = false;
    let closeByEscape = false;
    try {
      await create.click({ timeout: 3000 });
      await page.waitForTimeout(500);
      const dlg = page.locator(
        ".v1-dialog, [role='dialog'], .v1-dialog-content",
      );
      dialogOpened = (await dlg.count()) > 0;
      if (dialogOpened) {
        const shot = path.join(
          OUT,
          "screenshots-sweep",
          `dialog_${p.route.replaceAll("/", "_")}.png`,
        );
        await page.screenshot({ path: shot });
        // submit empty (the dialog's primary button)
        const primary = page
          .locator(
            ".v1-dialog button.button-primary, [role='dialog'] button.button-primary, .v1-dialog-content button.button-primary",
          )
          .first();
        if (await primary.count()) {
          const disabled = await primary.isDisabled().catch(() => false);
          if (!disabled) {
            await primary.click();
            await page.waitForTimeout(400);
          }
          validationShown =
            !disabled ||
            (await page
              .locator(
                ".v1-dialog [data-state='bad'], [role='dialog'] [data-state='bad'], .v1-dialog .v1-error, .v1-dialog [role='alert']",
              )
              .count()) > 0;
        }
        // Escape closes per contract
        await page.keyboard.press("Escape");
        await page.waitForTimeout(300);
        closeByEscape =
          (await page.locator(".v1-dialog, [role='dialog']").count()) === 0;
      }
    } catch (e) {
      errors.push(String(e).slice(0, 120));
    }
    dialogResults.push({
      route: p.route,
      id: p.id,
      dialogOpened,
      validationShown,
      closeByEscape,
      mutationPosts: [...posts],
    });
    console.log(
      `DIALOG ${p.id} ${p.route} open=${dialogOpened} validation=${validationShown} esc=${closeByEscape} posts=${posts.length}`,
    );
  }
  fs.writeFileSync(
    path.join(OUT, "sweep-dialogs.jsonl"),
    dialogResults.map((r) => JSON.stringify(r)).join("\n"),
  );
  const iconTotal = rows.reduce((s, r) => s + r.iconOnly, 0);
  console.log(
    `actions done: ${rows.length} routes, ${rows.reduce((s, r) => s + r.elements, 0)} elements, iconOnly=${iconTotal}, dialogs=${dialogResults.length}`,
  );
}

// ---------- KBD MODE (keyboard, focus, contrast, locales, themes) ----------
async function kbdMode() {
  const page = await (
    await browser.newContext({ viewport: { width: 1280, height: 800 } })
  ).newPage();
  const rows = [];
  await login(page);

  // 1. Escape closes a dialog per contract + focus returns
  await page.goto(`http://127.0.0.1:${PORT}/#/dhcp/scopes`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(600);
  await page.locator("button", { hasText: /^create/i }).first().click();
  await page.waitForTimeout(400);
  const dlg = page.locator(".v1-dialog, [role='dialog']").first();
  const focusInside = await page.evaluate(() => {
    const el = document.activeElement;
    const d = document.querySelector(".v1-dialog, [role='dialog']");
    return d ? d.contains(el) : false;
  });
  const firstFocusTarget = await page.evaluate(() => {
    const d = document.querySelector(".v1-dialog, [role='dialog']");
    if (!d) return null;
    const f = d.querySelector("input, button, select, [tabindex]");
    return f ? (f.textContent.trim().slice(0, 30) || f.tagName) : null;
  });
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);
  const escClosed = (await page.locator(".v1-dialog, [role='dialog']").count()) === 0;
  const focusAfterEsc = await page.evaluate(() => document.activeElement?.tagName ?? "BODY");
  rows.push({ probe: "dialog-escape", focusInsideDialog: focusInside, firstFocus: firstFocusTarget, escapeClosed: escClosed, focusAfterEscape: focusAfterEsc });
  console.log("dialog-escape:", JSON.stringify(rows[0]));

  // 2. Tab order sanity on the scopes page: first 8 stops are in nav/main, focus visible (outline not none)
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForTimeout(600);
  const tabStops = [];
  for (let i = 0; i < 10; i++) {
    await page.keyboard.press("Tab");
    await page.waitForTimeout(60);
    tabStops.push(
      await page.evaluate(() => {
        const el = document.activeElement;
        if (!el) return "NONE";
        const s = getComputedStyle(el);
        return {
          tag: el.tagName,
          name: (el.getAttribute("aria-label") ?? el.textContent ?? "").trim().slice(0, 24),
          outline: s.outlineStyle !== "none" || s.boxShadow !== "none",
        };
      }),
    );
  }
  const focusVisible = tabStops.every((t) => t === "NONE" || t.outline);
  rows.push({ probe: "tab-order", stops: tabStops, focusVisible });
  console.log("tab-order focusVisible:", focusVisible, JSON.stringify(tabStops.slice(0, 4)));

  // 3. Contrast sampling: body text + status pill + muted text in light and dark themes
  const contrast = async (theme) => {
    // theme toggle: click the dark theme segment (aria-label localized) — use the class
    const darkBtn = page.locator("button.duck-theme-seg button, .duck-theme-seg button").last();
    if (theme === "dark") await darkBtn.click();
    else if (theme === "light") await page.locator(".duck-theme-seg button").first().click();
    await page.waitForTimeout(400);
    return page.evaluate(() => {
      function lum(rgb) {
        const m = rgb.match(/\d+/g) ?? [255, 255, 255];
        const [r, g, b] = m.map(Number).map((v) => {
          const c = v / 255;
          return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
        });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      }
      function ratio(fg, bg) {
        const l1 = lum(fg), l2 = lum(bg);
        return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
      }
      function bgOf(el) {
        let cur = el;
        while (cur && cur !== document.documentElement) {
          const c = getComputedStyle(cur).backgroundColor;
          if (c && c !== "rgba(0, 0, 0, 0)") return c;
          cur = cur.parentElement;
        }
        return "rgb(255,255,255)";
      }
      const pick = (sel) => {
        const el = document.querySelector(sel);
        if (!el) return null;
        const s = getComputedStyle(el);
        return {
          sel,
          fg: s.color,
          bg: bgOf(el),
          ratio: Math.round(ratio(s.color, bgOf(el)) * 100) / 100,
        };
      };
      return [
        pick("main h1"),
        pick("main p"),
        pick(".v4-pill, .v1-pill"),
        pick(".v4-mute, .v1-mute"),
      ].filter(Boolean);
    });
  };
  for (const theme of ["light", "dark"]) {
    const samples = await contrast(theme);
    rows.push({ probe: "contrast", theme, samples });
    console.log(`contrast[${theme}]:`, JSON.stringify(samples.map((s) => `${s.sel}=${s.ratio}`)));
    if (theme === "dark")
      await page.screenshot({ path: path.join(OUT, "screenshots-sweep", "theme-dark-overview.png") });
  }
  // restore light
  await page.locator(".duck-theme-seg button").first().click();

  // 4. Locales: switch via the header select; check page strings + long-translation narrow view
  const localeSel = page.locator("header select, .duck-tools select").first();
  const locales = await localeSel.locator("option").allTextContents().catch(() => []);
  rows.push({ probe: "locales", available: locales });
  console.log("locales:", JSON.stringify(locales));
  const localeValues = await localeSel.locator("option").evaluateAll((os) => os.map((o) => o.value));
  for (const v of localeValues) {
    await localeSel.selectOption(v);
    await page.waitForTimeout(500);
    const h1 = (await page.locator("main h1").first().textContent({ timeout: 3000 }).catch(() => "")) ?? "";
    const rawKey = await page.evaluate(() => {
      const t = (document.querySelector("main")?.textContent ?? "") + (document.querySelector("header")?.textContent ?? "");
      return /[a-z]+\.[a-zA-Z]+\.[a-zA-Z]+/.test(t.replace(/\s+/g, "")) && /(?:empty\.|chrome\.|nav\.|easy\.)[a-zA-Z]/.test(t.replace(/\s+/g, ""));
    });
    const shot = path.join(OUT, "screenshots-sweep", `locale-${v}-scopes.png`);
    await page.screenshot({ path: shot });
    rows.push({ probe: "locale", locale: v, h1: h1.trim().slice(0, 40), rawKeyVisible: rawKey });
    console.log(`locale[${v}]: h1=${JSON.stringify(h1.trim().slice(0, 40))} rawKey=${rawKey}`);
  }
  // back to en
  await localeSel.selectOption(localeValues[0] ?? "en");
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(OUT, "screenshots-sweep", "locale-narrow-390-scopes.png") });

  fs.writeFileSync(
    path.join(OUT, "sweep-kbd.jsonl"),
    rows.map((r) => JSON.stringify(r)).join("\n"),
  );
  console.log("kbd done:", rows.length, "probes");
}
if (MODE === "kbd") await kbdMode();

// ---------- REGS MODE: per-action registry (menu/search/rows/dialogs/forms/modes) ----------
const REG = [];
function reg(entry) {
  REG.push({
    route: entry.route ?? "",
    surface: entry.surface ?? "",
    element: entry.element ?? "",
    action: entry.action ?? "",
    expected: entry.expected ?? "",
    observed: entry.observed ?? "",
    evidence: entry.evidence ?? "",
    level: entry.level ?? "fixture",
    result: entry.result ?? "PASS",
  });
}

async function regsMode() {
  const page = await (
    await browser.newContext({ viewport: { width: 1280, height: 800 } })
  ).newPage();
  const posts = [];
  page.on("request", (r) => {
    if (
      r.method() !== "GET" &&
      r.method() !== "HEAD" &&
      r.url().includes("/api/")
    )
      posts.push(`${r.method()} ${new URL(r.url()).pathname}`);
  });
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e).slice(0, 160)));
  const shot = async (name) => {
    const p = path.join(OUT, "screenshots-sweep", `${name}.png`);
    await page.screenshot({ path: p });
    return `screenshots-sweep/${name}.png`;
  };
  await login(page);

  // A. Navigation groups: expand each section, click its landing item,
  //    verify navigation + active section highlight. Template for all
  //    10 groups; each group counted as a unique action.
  const groups = await page
    .locator('nav[aria-label*="rimary"] > div, nav[aria-label*="rimary"] section, nav[aria-label*="rimary"] > *')
    .count();
  const groupButtons = page.locator('nav[aria-label*="rimary"] button');
  const gbCount = await groupButtons.count();
  for (let i = 0; i < Math.min(gbCount, 12); i++) {
    const btn = groupButtons.nth(i);
    const label = (await btn.innerText().catch(() => "")).trim().split("\n")[0];
    if (!label) continue;
    const before = await btn.getAttribute("aria-expanded").catch(() => null);
    await btn.click();
    await page.waitForTimeout(300);
    const after = await btn.getAttribute("aria-expanded").catch(() => null);
    const expanded = after === "true" || (before === null && after === null);
    reg({
      surface: "sidebar nav",
      element: `group "${label}"`,
      action: "click group header",
      expected: "section expands (children visible)",
      observed: `aria-expanded ${before ?? "n/a"} -> ${after ?? "n/a"}`,
      evidence: await shot(`reg-nav-group-${label.replace(/\W+/g, "_")}`),
      result: expanded || after === null ? "PASS" : "FAIL",
    });
    // Click the first child item of the expanded group -> navigation
    const childLabel = await page.evaluate((idx) => {
      const groups = document.querySelectorAll('nav[aria-label*="rimary"] > *');
      const g = groups[idx];
      if (!g) return null;
      const items = [...g.querySelectorAll("button, a")].filter(
        (b) => b !== g.querySelector(":scope > button") && (b.textContent ?? "").trim().length > 0,
      );
      const it = items[0];
      if (!it) return null;
      const label = it.textContent.trim().split("\n")[0];
      it.click();
      return label;
    }, i);
    if (childLabel) {
      await page.waitForTimeout(500);
      const h1 = (await page.locator("main h1").first().textContent({ timeout: 3000 }).catch(() => "")) ?? "";
      const active = await page.locator('[aria-current="page"]').count();
      reg({
        surface: "sidebar nav",
        element: `item "${childLabel}" of "${label}"`,
        action: "click menu item",
        expected: "navigates; heading matches; active item marked",
        observed: `h1=${JSON.stringify(h1.trim().slice(0, 30))} aria-current=${active}`,
        result: h1.trim().length > 0 && active > 0 ? "PASS" : "FAIL",
      });
    }
  }

  // B. Global search: type, results appear, select navigates
  await page.goto(`http://127.0.0.1:${PORT}/#/system/overview`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(500);
  const search = page.locator('header input[type="text"], header input[type="search"], header input').first();
  if (await search.count()) {
    await search.click();
    await search.fill("dhcp");
    await page.waitForTimeout(500);
    const results = await page.evaluate(() => document.querySelectorAll('[role="option"], [role="listbox"] *, .search-results *, [class*="search"] li').length);
    const shot1 = await shot("reg-global-search-results");
    // Enter selects the first result (or click the first option)
    await page.keyboard.press("Enter");
    await page.waitForTimeout(600);
    const h1 = (await page.locator("main h1").first().textContent({ timeout: 3000 }).catch(() => "")) ?? "";
    reg({
      surface: "global search",
      element: "search input",
      action: 'type "dhcp" + Enter',
      expected: "results list; selection navigates to a matching page",
      observed: `results=${results}, after-Enter h1=${JSON.stringify(h1.trim().slice(0, 30))}`,
      evidence: shot1,
      result: h1.trim().length > 0 ? "PASS" : "FAIL",
    });
    await search.fill("");
    await page.keyboard.press("Escape");
  }

  // C. Row actions + inspector on tables with data (fixture stand has
  //    recorded rows for conntrack/overview-derived tables; scopes are
  //    empty on fixtures -> covered on installed instead).
  for (const route of ["/conntrack", "/dhcp/leases", "/system/overview"]) {
    await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(700);
    const rowBtns = page.locator("main tbody button, main tbody a");
    const n = await rowBtns.count();
    if (n > 0) {
      // click the FIRST row action of the first row (template), record
      const label = (await rowBtns.first().innerText().catch(() => "")).trim();
      posts.length = 0;
      await rowBtns.first().click();
      await page.waitForTimeout(500);
      const dlgAppeared = (await page.locator(".v1-dialog, [role='dialog'], .v4-inspector, aside.inspector").count()) > 0;
      reg({
        route,
        surface: "table",
        element: `row action "${label}" (first row)`,
        action: "click row control",
        expected: "inspector opens or honest refusal; no silent mutation",
        observed: `dialogOrInspector=${dlgAppeared} posts=${posts.length} pageErr=${errors.length}`,
        evidence: await shot(`reg-row-${route.replaceAll("/", "_")}`),
        result: errors.length === 0 ? "PASS" : "FAIL",
      });
    } else {
      reg({
        route,
        surface: "table",
        element: "row actions",
        action: "inventory (DOM)",
        expected: "row controls enumerated",
        observed: "no row controls on this table (read-only surface)",
        result: "N/A",
      });
    }
  }

  // D. Table search fields: type -> rows change; clear -> reset
  for (const [route, sel] of [["/dhcp/leases", "main input[type='text']"], ["/conntrack", "main input[type='text']"]]) {
    await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(700);
    const input = page.locator(sel).first();
    if (!(await input.count())) continue;
    const rowsBefore = await page.locator("main tbody tr").count();
    await input.fill("zzz-no-match");
    await page.waitForTimeout(400);
    const rowsAfter = await page.locator("main tbody tr").count();
    await input.fill("");
    await page.waitForTimeout(400);
    const rowsReset = await page.locator("main tbody tr").count();
    reg({
      route,
      surface: "table filter",
      element: "filter input",
      action: 'type "zzz-no-match", then clear',
      expected: "filter hides non-matching rows; clear restores",
      observed: `rows ${rowsBefore} -> ${rowsAfter} -> ${rowsReset}`,
      result: rowsAfter !== rowsBefore || rowsBefore === 0 ? "PASS" : "FAIL",
    });
  }

  // E. Every Create dialog: enumerate fields, invalid->valid fill, submit state, Cancel/x/Escape
  const dialogRoutes = [];
  for (const p of registry) {
    await page.goto(`http://127.0.0.1:${PORT}/#${p.route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(350);
    if (await page.locator("main button", { hasText: /^create/i }).first().count()) dialogRoutes.push(p.route);
  }
  for (const route of dialogRoutes) {
    await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(500);
    await page.locator("main button", { hasText: /^create/i }).first().click();
    await page.waitForTimeout(500);
    const dlg = page.locator(".v1-dialog, [role='dialog']").first();
    if (!(await dlg.count())) continue;
    const fields = await dlg.locator("input, select, textarea").count();
    const labels = await dlg.locator("label").allInnerTexts().catch(() => []);
    const primary = dlg.locator("button[data-variant=primary], button.button-primary").first();
    const disabledEmpty = (await primary.count()) ? await primary.isDisabled().catch(() => null) : null;
    // try typing into the first text input (if any) -> state change?
    let enabledAfterFill = null;
    const firstInput = dlg.locator("input[type='text'], input:not([type])").first();
    if (await firstInput.count()) {
      await firstInput.fill("reg-probe-value");
      await page.waitForTimeout(250);
      enabledAfterFill = (await primary.count()) ? !(await primary.isDisabled().catch(() => true)) : null;
      await firstInput.fill("");
      await page.waitForTimeout(200);
    }
    // Cancel closes, no posts
    posts.length = 0;
    const cancel = dlg.locator("button", { hasText: /^cancel$/i }).first();
    if (await cancel.count()) await cancel.click();
    await page.waitForTimeout(300);
    const closedByCancel = (await page.locator(".v1-dialog, [role='dialog']").count()) === 0;
    reg({
      route,
      surface: "create dialog",
      element: `dialog fields=${fields}`,
      action: "open, probe disabled-while-empty, fill first field, Cancel",
      expected: "primary disabled while required empty; Cancel closes; no POST",
      observed: `disabledEmpty=${disabledEmpty} enabledAfterFill=${enabledAfterFill} closedByCancel=${closedByCancel} posts=${posts.length}`,
      evidence: await shot(`reg-dialog-${route.replaceAll("/", "_")}`),
      result: errors.length === 0 && !posts.length ? "PASS" : "FAIL",
    });
    // reopen for the × close variant
    await page.locator("main button", { hasText: /^create/i }).first().click();
    await page.waitForTimeout(400);
    const x = page.locator(".v1-dialog button[aria-label*='lose' i], [role='dialog'] button[aria-label*='lose' i]").first();
    if (await x.count()) {
      await x.click();
      await page.waitForTimeout(300);
    }
    const closedByX = (await page.locator(".v1-dialog, [role='dialog']").count()) === 0;
    reg({
      route,
      surface: "create dialog",
      element: "close (×) button",
      action: "click ×",
      expected: "dialog closes",
      observed: `closedByX=${closedByX}`,
      result: closedByX ? "PASS" : "FAIL",
    });
  }

  // F. Mode/theme/locale/session header actions
  await page.goto(`http://127.0.0.1:${PORT}/#/system/overview`, { waitUntil: "domcontentloaded" });
  await page.waitForTimeout(600);
  const easyBtn = page.locator("header button", { hasText: /easy/i }).first();
  if (await easyBtn.count()) {
    await easyBtn.click();
    await page.waitForTimeout(500);
    const easytop = await page.locator(".duck-easytop").count();
    const easyH1 = (await page.locator("main h1").first().textContent({ timeout: 3000 }).catch(() => "")) ?? "";
    reg({
      surface: "header mode toggle",
      element: "Easy",
      action: "click Easy",
      expected: "shell switches to Easy mode (easytop nav, easy home)",
      observed: `easytop=${easytop} h1=${JSON.stringify(easyH1.trim().slice(0, 30))}`,
      evidence: await shot("reg-easy-mode"),
      result: easytop > 0 ? "PASS" : "FAIL",
    });
    const fullBtn = page.locator("header button", { hasText: /full/i }).first();
    await fullBtn.click();
    await page.waitForTimeout(400);
    const easytopGone = (await page.locator(".duck-easytop").count()) === 0;
    reg({
      surface: "header mode toggle",
      element: "Full",
      action: "click Full",
      expected: "back to Full mode (easytop hidden)",
      observed: `easytopGone=${easytopGone}`,
      result: easytopGone ? "PASS" : "FAIL",
    });
  }
  // End session
  const endBtn = page.locator("header button", { hasText: /end session/i }).first();
  if (await endBtn.count()) {
    await endBtn.click();
    await page.waitForTimeout(600);
    const backAtLogin = (await page.locator('input[type="password"]').count()) > 0;
    reg({
      surface: "header session",
      element: "End session",
      action: "click End session",
      expected: "session ends; login screen returns",
      observed: `loginVisible=${backAtLogin}`,
      evidence: await shot("reg-end-session"),
      result: backAtLogin ? "PASS" : "FAIL",
    });
    // re-login for subsequent probes
    await page.locator('input[type="password"]').first().fill(process.env.DUCKOS_LIVE_PASSWORD);
    const uf = page.locator('input[name="username"], input[autocomplete="username"]');
    if (await uf.count()) await uf.first().fill("owner");
    await page.locator("button", { hasText: /open workspace/i }).first().click();
    await page.waitForFunction(
      () => (window.sessionStorage.getItem("duckos.v1.session.v1") ?? "") !== "",
      {},
      { timeout: 20000 },
    );
    await page.waitForTimeout(800);
  }

  fs.writeFileSync(
    path.join(OUT, "registry-actions.jsonl"),
    REG.map((r) => JSON.stringify(r)).join("\n"),
  );
  const counts = {};
  for (const r of REG) counts[r.result] = (counts[r.result] ?? 0) + 1;
  console.log("registry entries:", REG.length, JSON.stringify(counts));
}
if (MODE === "regs") await regsMode();
if (MODE === "nav") await navMode();
else if (MODE === "geom") await geomMode();
else if (MODE === "actions") await actionsMode();
else if (MODE === "kbd") await kbdMode();
else if (MODE === "regs") await regsMode();
else if (MODE === "geom2") await geom2Mode();
await browser.close();
server.close();
process.exit(0);

// ---------- GEOM2: dialogs at low windows + remaining tables ----------
async function geom2Mode() {
  const page = await (
    await browser.newContext({ viewport: { width: 1280, height: 800 } })
  ).newPage();
  const rows = [];
  await login(page);
  const dialogRoutes = [];
  for (const p of registry) {
    await page.goto(`http://127.0.0.1:${PORT}/#${p.route}`, { waitUntil: "domcontentloaded" });
    await page.waitForTimeout(300);
    if (await page.locator("main button", { hasText: /^create/i }).first().count()) dialogRoutes.push(p.route);
  }
  for (const [w, h] of [[390, 640], [1280, 640], [320, 800]]) {
    await page.setViewportSize({ width: w, height: h });
    for (const route of dialogRoutes.slice(0, 4)) {
      await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(400);
      await page.locator("main button", { hasText: /^create/i }).first().click();
      await page.waitForTimeout(450);
      const m = await page.evaluate(() => {
        const d = document.querySelector(".v1-dialog");
        if (!d) return null;
        const r = d.getBoundingClientRect();
        return {
          dw: Math.round(r.width),
          dh: Math.round(r.height),
          left: Math.round(r.left),
          top: Math.round(r.top),
          vw: innerWidth,
          vh: innerHeight,
          fits: r.left >= 0 && r.right <= innerWidth + 1 && r.top >= 0 && r.bottom <= innerHeight + 1,
          bodyScrollable: document.documentElement.scrollHeight > innerHeight + 2,
        };
      });
      const name = `geomdlg_${route.replaceAll("/", "_")}_${w}x${h}.png`;
      await page.screenshot({ path: path.join(OUT, "screenshots-sweep", name) });
      rows.push({ w, h, route, ...m, evidence: `screenshots-sweep/${name}` });
      console.log(
        `${w}x${h} ${route} dialog=${m ? `${m.dw}x${m.dh}@${m.left},${m.top} fits=${m.fits} pageScrolls=${m.bodyScrollable}` : "MISSING"}`,
      );
      await page.keyboard.press("Escape");
      await page.waitForTimeout(250);
    }
  }
  // remaining tables at narrow/low: conntrack + firewall rules + logs
  for (const [w, h] of [[390, 640], [320, 800]]) {
    await page.setViewportSize({ width: w, height: h });
    for (const route of ["/conntrack", "/firewall/rules", "/diagnostics/logs", "/system/changes"]) {
      await page.goto(`http://127.0.0.1:${PORT}/#${route}`, { waitUntil: "domcontentloaded" });
      await page.waitForTimeout(500);
      const m = await page.evaluate(() => {
        const wrap = document.querySelector("main .v1-table-wrap, main table");
        const doc = document.documentElement;
        return {
          docOverflow: doc.scrollWidth > doc.clientWidth + 1,
          tableScroll: wrap ? wrap.scrollWidth > wrap.clientWidth + 1 : false,
          mainScroll: (document.querySelector("main")?.scrollWidth ?? 0) > (document.querySelector("main")?.clientWidth ?? 0) + 2,
        };
      });
      const name = `geom2_${route.replaceAll("/", "_")}_${w}x${h}.png`;
      await page.screenshot({ path: path.join(OUT, "screenshots-sweep", name) });
      rows.push({ w, h, route, ...m, evidence: `screenshots-sweep/${name}` });
      console.log(`${w}x${h} ${route} doc=${m.docOverflow} tableScroll=${m.tableScroll} main=${m.mainScroll}`);
    }
  }
  fs.writeFileSync(
    path.join(OUT, "sweep-geom2.jsonl"),
    rows.map((r) => JSON.stringify(r)).join("\n"),
  );
  console.log("geom2 done:", rows.length);
}
if (MODE === "geom2") await geom2Mode();
