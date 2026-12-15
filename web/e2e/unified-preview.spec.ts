// Browser/layout coverage against explicitly synthetic API fixtures.
// This suite does not claim Linux or production API execution evidence.
import { test, expect, type Page } from "@playwright/test";
import { v4t } from "../src/i18n/v4-strings";
import { ALL_PAGES } from "../src/pages/registry";

async function prepare(page: Page, locale: string) {
  await page.addInitScript((locale) => {
    sessionStorage.setItem("duckos.v1.session.v1", "synthetic-browser-fixture");
    localStorage.setItem(
      "duckos.v1.prefs.v1",
      JSON.stringify({
        locale,
        theme: "system",
        mode: "full",
        sidebarCollapsed: false,
      }),
    );
  }, locale);
  await page.route("**/api/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/v1/auth/status") return route.fulfill({ status: 404 });
    if (path === "/api/v1/health")
      return route.fulfill({ json: { status: "ok", schemaVersion: "1" } });
    if (
      path === "/api/v1/xray/servers" ||
      path === "/api/v1/xray/center/groups"
    )
      return route.fulfill({ json: [] });
    if (path === "/api/v1/xray/center/storage")
      return route.fulfill({ json: { domains: {} } });
    if (path === "/api/v1/xray/center/nodes")
      return route.fulfill({
        json: [
          {
            id: "synthetic-node",
            name: "Synthetic long node label — проверка длинного имени узла",
            status: "active",
            lastSeenAt: new Date().toISOString(),
          },
        ],
      });
    if (path === "/api/v1/multiwan")
      return route.fulfill({
        json: {
          configurationAvailable: false,
          topology: { schemaVersion: "1", groups: [] },
          selections: {},
          health: {},
        },
      });
    return route.fulfill({
      status: 503,
      json: { message: "API intentionally unavailable in browser fixture" },
    });
  });
}

for (const width of [320, 360, 375, 400, 560, 768, 920, 1100, 1440]) {
  for (const locale of ["en", "ru", "de", "es"]) {
    test(`${width}px ${locale}: navigation, Center, themes and containment`, async ({
      page,
    }) => {
      const errors: string[] = [];
      page.on("pageerror", (error) => errors.push(error.message));
      await prepare(page, locale);
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/#/tunnels/xray/profiles");
      await expect(page.locator(".xray-center")).toBeVisible();
      await expect(page.locator(".xray-table").last()).toContainText(
        "Synthetic long node label",
      );
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(width + 1);
      if (
        (width === 320 && locale === "en") ||
        (width === 1440 && locale === "ru")
      ) {
        await page.screenshot({
          path: `test-results/unified-center-${width}-${locale}.png`,
          fullPage: false,
        });
      }
      for (const index of [0, 1, 2]) {
        await page.locator(".duck-theme-seg button").nth(index).click();
        await expect(
          page.locator(".duck-theme-seg button").nth(index),
        ).toHaveAttribute("aria-pressed", "true");
      }
      if (width <= 920) await page.locator(".duck-menu-btn").click();
      const groups = page.locator(".duck-rail-group-label");
      await groups.first().click();
      await expect(groups.first()).toHaveAttribute("aria-expanded", "true");
      if (width > 920) {
        await page.locator(".duck-rail-collapse").click();
        await groups.first().click();
        await expect(groups.first()).toHaveAttribute("aria-expanded", "true");
      }
      if (width <= 920) await page.locator(".duck-rail-close").click();
      await page.getByRole("link", { name: "DuckOS home" }).click();
      await expect(page).toHaveURL(/#\/system\/overview$/);
      for (const group of await groups.all())
        await expect(group).toHaveAttribute("aria-expanded", "false");
      await page.goto("/#/wan/failover");
      await expect(page.locator(".v4-card-head button").first()).toBeDisabled();
      expect(errors).toEqual([]);
    });
  }
}

test("all 99 registered routes render with unavailable contracts", async ({
  page,
}) => {
  test.setTimeout(180_000);
  await prepare(page, "en");
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  for (const entry of ALL_PAGES) {
    await page.goto(`/#${entry.route}`);
    await expect(page.locator(".duck-main")).toBeVisible();
    await expect(
      page.locator(".duck-pagebar-crumb [aria-current=page]"),
    ).toHaveText(entry.name);
    await expect(page.locator(".v1-error-screen")).toHaveCount(0);
  }
  expect(errors).toEqual([]);
});

// Canonical config API fixtures exercise form layout and explicit confirmation.
for (const width of [320, 360, 375, 400, 560, 768, 920, 1100, 1440]) {
  for (const locale of ["en", "ru", "de", "es"] as const) {
    test(`${width}px ${locale}: router policy forms and manual Safe Apply`, async ({
      page,
    }) => {
      await prepare(page, locale);
      let pending = false;
      const writes: string[] = [];
      await page.route("**/api/v1/config/**", async (route) => {
        const path = new URL(route.request().url()).pathname;
        if (route.request().method() !== "GET") writes.push(path);
        if (path.endsWith("/current"))
          return route.fulfill({
            json: {
              revision: "fixture-one",
              reconciled: true,
              startup: "ready",
              configuration: {
                version: 1,
                interfaces: [
                  {
                    id: "lan",
                    name: "br-lan",
                    role: "lan",
                    addresses: ["192.0.2.1/24"],
                  },
                ],
              },
              router: {
                available: true,
                configured: false,
                runtimeActive: false,
                clientCount: 0,
                generalUdpAvailable: false,
                automaticFallbackAvailable: false,
              },
            },
          });
        if (path.endsWith("/status"))
          return route.fulfill({
            json: {
              current: { id: "fixture-one" },
              ...(pending
                ? {
                    pending: {
                      id: "a".repeat(32),
                      phase: "pending",
                      deadline: "2026-10-27T12:00:00Z",
                      remainingMs: 90000,
                      supportedActions: ["confirm", "rollback"],
                    },
                  }
                : {}),
            },
          });
        if (path.endsWith("/diff"))
          return route.fulfill({
            json: {
              baseRevision: "fixture-one",
              diffDigest: "fixture-digest",
              findings: [],
            },
          });
        if (path.endsWith("/apply")) {
          pending = true;
          return route.fulfill({
            json: { transactionId: "a".repeat(32), phase: "pending" },
          });
        }
        return route.fulfill({ status: 503 });
      });
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/#/routing/policies");
      const form = page.locator(".router-proxy");
      const groups = form.locator("fieldset");
      await expect(groups.first()).toBeEnabled();
      await groups.first().locator("select").selectOption("vless-tls");
      await expect(groups.first().locator("input")).toHaveCount(6);
      for (const input of await form
        .locator("input:not([type=checkbox]), select")
        .all()) {
        const box = await input.boundingBox();
        expect(box).not.toBeNull();
        expect(box!.width).toBeGreaterThan(80);
        expect(box!.height).toBeGreaterThanOrEqual(38);
        expect(box!.x).toBeGreaterThanOrEqual(0);
        expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
      }
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(width + 1);
      for (const theme of [0, 1, 2]) {
        await page.locator(".duck-theme-seg button").nth(theme).click();
        await expect(
          page.locator(".duck-theme-seg button").nth(theme),
        ).toHaveAttribute("aria-pressed", "true");
      }
      if (
        (width === 320 && locale === "ru") ||
        (width === 1440 && locale === "de")
      ) {
        await form.locator("h2").first().scrollIntoViewIfNeeded();
        await page.screenshot({
          path: `test-results/router-forms-${width}-${locale}.png`,
          fullPage: true,
        });
      }
      // The empty fixture candidate is accepted only by this synthetic server.
      await form.locator(":scope > button").click();
      expect(writes).toEqual(["/api/v1/config/diff"]);
      await form
        .getByRole("button", { name: v4t(locale, "routerProxy.apply") })
        .click();
      await expect(form.getByRole("status")).toContainText("90");
      expect(writes).toEqual(["/api/v1/config/diff", "/api/v1/config/apply"]);
    });
  }
}

for (const width of [320, 360, 375, 400, 560, 768, 920, 1100, 1440]) {
  for (const locale of ["en", "ru", "de", "es"] as const) {
    test(`${width}px ${locale}: guest forms explain unavailable activation`, async ({
      page,
    }) => {
      await prepare(page, locale);
      await page.route("**/api/v1/portal", (route) =>
        route.fulfill({
          json: {
            configurationAvailable: false,
            recoveryRequired: false,
            config: {
              schemaVersion: "1",
              enabled: false,
              interfaceId: "guest",
              interfaceName: "brguest",
              portalPort: 8080,
              sessionTtl: "4h",
              maxSessions: 16,
            },
            sessions: [],
            authorizedIps: [],
            pageListening: false,
          },
        }),
      );
      await page.route("**/api/v1/hotel/rooms", (route) =>
        route.fulfill({ json: { model: { rooms: [] } } }),
      );
      await page.setViewportSize({ width, height: 900 });
      await page.goto("/#/services/portal");
      await expect(
        page.getByText(v4t(locale, "portal.safeApplyUnavailable")),
      ).toBeVisible();
      await expect(
        page.getByRole("button", { name: v4t(locale, "portal.addRoom") }),
      ).toBeDisabled();
      await expect(
        page.getByRole("button", { name: v4t(locale, "portal.authorize") }),
      ).toBeDisabled();
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(width + 1);
      for (const input of await page.locator(".v4-form-row input").all()) {
        const box = await input.boundingBox();
        expect(box).not.toBeNull();
        expect(box!.x).toBeGreaterThanOrEqual(0);
        expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
      }
      if (width === 320 && locale === "ru")
        await page.screenshot({
          path: "test-results/guest-forms-320-ru.png",
          fullPage: true,
        });
    });
  }
}

for (const width of [320, 360, 375, 400, 560, 768, 920, 1100, 1440]) {
  for (const locale of ["en", "ru", "de", "es"] as const) {
    test(`${width}px ${locale}: radio drafts preserve peers and activation stays gated`, async ({
      page,
    }) => {
      await prepare(page, locale);
      await page.setViewportSize({ width, height: 1000 });
      const ref = JSON.stringify({
        id: "a".repeat(32),
        revision: "b".repeat(32),
        keyId: "c".repeat(32),
        purpose: "wifi-ap",
      });
      let wifiPlan = {
        schemaVersion: "1",
        aps: [
          {
            id: "other",
            name: "Other",
            ssid: "Other",
            interface: "wlan0",
            band: "2g",
            channel: 6,
            security: "wpa2-psk",
            passphraseRef: ref,
            enabled: true,
          },
        ],
        generated: 0,
      };
      let cellPlan = {
        schemaVersion: "1",
        profiles: [
          {
            id: "other",
            name: "Other",
            apn: "other.example",
            ipType: "ipv4v6",
            auth: "none",
            enabled: true,
            allowRoaming: false,
            metered: true,
          },
        ],
        activeProfile: "other",
        generated: 0,
      };
      const writes: string[] = [];
      await page.route("**/api/v1/wifi", (route) =>
        route.fulfill({
          json: {
            topology: wifiPlan,
            capability: {
              supported: true,
              interface: "wlan0",
              driver: "nl80211",
              bands: ["2g"],
            },
            health: { other: "conflicted" },
            stations: {},
            applyAvailable: false,
            planEditable: true,
            runtimeActive: false,
          },
        }),
      );
      await page.route("**/api/v1/wifi/topology", async (route) => {
        writes.push("wifi");
        wifiPlan = route.request().postDataJSON();
        return route.fulfill({ json: { status: "ok" } });
      });
      await page.route("**/api/v1/modems", (route) =>
        route.fulfill({ json: { supported: true, modems: [] } }),
      );
      await page.route("**/api/v1/cellular", (route) =>
        route.fulfill({
          json: {
            schemaVersion: "1",
            supported: true,
            state: "registered",
            controlAvailable: false,
            planEditable: true,
            sim: { present: true, state: "ready" },
          },
        }),
      );
      await page.route("**/api/v1/cellular/plan", async (route) => {
        if (route.request().method() === "PUT") {
          writes.push("cellular");
          cellPlan = route.request().postDataJSON();
          return route.fulfill({ json: { status: "ok" } });
        }
        return route.fulfill({ json: cellPlan });
      });
      const wifiRoute = ALL_PAGES.find((p) => p.id === "P025")!.route;
      await page.goto(`/#${wifiRoute}`);
      await expect(
        page.getByText(v4t(locale, "wifi.safeApplyUnavailable")),
      ).toBeVisible();
      await expect(
        page.getByRole("button", {
          name: v4t(locale, "wifi.apply"),
          exact: true,
        }),
      ).toBeDisabled();
      await page
        .getByRole("button", {
          name: v4t(locale, "wifi.editPlan"),
          exact: true,
        })
        .click();
      await page.locator("#wifi-ssid").fill("Synthetic second AP");
      await page.locator("#wifi-secret-ref").fill(ref);
      await expect(page.locator("#wifi-secret-ref")).toBeVisible();
      if (
        (width === 320 && locale === "ru") ||
        (width === 1440 && locale === "de")
      )
        await page.screenshot({
          path: `test-results/rc2-wifi-${width}-${locale}.png`,
          fullPage: true,
        });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(width + 1);
      await page
        .getByRole("button", {
          name: v4t(locale, "wifi.savePlan"),
          exact: true,
        })
        .click();
      await expect(page.getByText(v4t(locale, "wifi.planSaved"))).toBeVisible();
      expect(wifiPlan.aps.map((a) => a.id)).toEqual(["other", "home"]);
      await page.goto(`/#${ALL_PAGES.find((p) => p.id === "P018")!.route}`);
      await expect(
        page.getByText(v4t(locale, "cellular.safeApplyUnavailable")),
      ).toBeVisible();
      await expect(
        page.getByRole("button", {
          name: v4t(locale, "cellular.connect"),
          exact: true,
        }),
      ).toBeDisabled();
      await page
        .getByRole("button", {
          name: v4t(locale, "cellular.editPlan"),
          exact: true,
        })
        .click();
      await page.locator("#cell-apn").fill("internet.example");
      if (
        (width === 320 && locale === "ru") ||
        (width === 1440 && locale === "de")
      )
        await page.screenshot({
          path: `test-results/rc2-cellular-${width}-${locale}.png`,
          fullPage: true,
        });
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBeLessThanOrEqual(width + 1);
      await page
        .getByRole("button", {
          name: v4t(locale, "cellular.savePlan"),
          exact: true,
        })
        .click();
      await expect(
        page.getByText(v4t(locale, "cellular.planSaved")),
      ).toBeVisible();
      expect(cellPlan.profiles.map((p) => p.id)).toEqual(["other", "main"]);
      expect(writes).toEqual(["wifi", "cellular"]);
    });
  }
}

test("compact rail keeps seven named sections, one current group and a full mobile drawer", async ({
  page,
}) => {
  await prepare(page, "ru");
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto("/#/tunnels/other");
  const rail = page.locator(".duck-rail");
  const vpn = rail.locator('[data-rail-group="vpn"] .duck-rail-group-label');
  const toggle = rail.locator(".duck-rail-collapse");
  await vpn.click();
  await expect(rail.locator('[aria-current="page"]')).toHaveText(
    "Другие туннели / NetBird",
  );
  await toggle.click();
  await expect(rail.locator(".duck-rail-item:visible")).toHaveCount(0);
  await expect(vpn).toHaveAccessibleName("VPN");
  await expect(vpn).toHaveAttribute("aria-expanded", "false");
  await expect(vpn).toHaveAttribute("aria-current", "true");
  await expect(rail.locator(".duck-rail-group-label:visible")).toHaveCount(7);
  const centered = await rail.evaluate((el) => {
    const rect = el.getBoundingClientRect();
    return [
      ...el.querySelectorAll(".duck-rail-group-icon, .duck-rail-collapse svg"),
    ].every((i) => {
      const r = i.getBoundingClientRect();
      return (
        r.width >= 18 &&
        Math.abs(r.x + r.width / 2 - rect.x - rect.width / 2) < 2
      );
    });
  });
  expect(centered).toBe(true);
  await page.setViewportSize({ width: 360, height: 720 });
  const openMenu = page.locator(".duck-menu-btn");
  const hint = openMenu.locator(".duck-tooltip");
  await openMenu.hover();
  await expect(hint).toHaveCSS("opacity", "1");
  expect((await hint.boundingBox())!.x).toBeGreaterThanOrEqual(0);
  await openMenu.click();
  await expect(hint).toBeHidden();
  await expect(vpn.locator(".duck-rail-group-title")).toBeVisible();
  await expect(vpn).toHaveAttribute("aria-expanded", "true");
  await expect(toggle).toBeHidden();
  await page.keyboard.press("Escape");
  await expect(page.locator(".duck-drawer-scrim")).toHaveCount(0);
  await page.setViewportSize({ width: 1280, height: 800 });
  await expect(vpn).toHaveAttribute("aria-expanded", "false");
  await vpn.click();
  await expect(vpn).toHaveAttribute("aria-expanded", "true");
  await expect(rail.locator('[aria-current="page"]')).toBeVisible();
});
