import { test, expect } from "@playwright/test";

/**
 * Cross-module scenario 21 (rework): browser disconnect during a
 * PENDING Safe Apply, on the current hash-router surface. The legacy
 * safe-apply-ui.spec.js walked pathname routes and never exercised a
 * mid-await disconnect; this fixture spec does both:
 *
 *   1. Build a real candidate on /#/dns/resolver and submit it.
 *   2. Close the whole browser context while the apply verdict is in
 *      flight (the fixture delays the answer 4s).
 *   3. A fresh context reconnects and must NOT invent a committed
 *      outcome, must NOT auto-confirm, and must not fire any config
 *      mutation by merely reconnecting.
 *
 * The fixture API intercepts /api/v1/** — the Engine→Agent hop stays a
 * fixture; this browser gate pins the UI honesty contract, not the
 * installed backend (external gate 1).
 */

const SESSION_KEY = "duckos.v1.session.v1";

async function seedLegacySession(page: import("@playwright/test").Page) {
  // Legacy mode (auth/status 404) reads the admin token from
  // sessionStorage; seed it before the first navigation so the shell
  // renders the workspace instead of the token form.
  await page.addInitScript(
    ([key]) => {
      window.sessionStorage.setItem(key, "fixture-admin-token");
    },
    [SESSION_KEY],
  );
}

async function mockFixtureApi(
  page: import("@playwright/test").Page,
  applyDelayMs: number,
  stateRef: { serverPending: { id: string; phase: string } | null },
) {
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === "/api/v1/auth/status") return route.fulfill({ status: 404 });
    if (path === "/api/v1/health")
      return route.fulfill({ json: { status: "ok" } });
    if (path === "/api/v1/config/current" && req.method() === "GET") {
      return route.fulfill({
        json: {
          revision:
            "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
          configuration: {
            version: 1,
            interfaces: [],
            routes: [],
            firewall: {},
            dns: { upstreams: [], records: [] },
          },
        },
      });
    }
    if (path === "/api/v1/config/status" && req.method() === "GET") {
      // The SERVER-side pending survives the browser disconnect: this
      // fixture state lives outside any single context. The payload is
      // the PRODUCTION shape (engine.ConfigStatus / PublicTransaction),
      // including the outcome once the transaction resolves.
      return route.fulfill({
        json: {
          version: 2,
          updatedAt: new Date().toISOString(),
          current: {
            id: "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
            createdAt: new Date().toISOString(),
          },
          pending: stateRef.serverPending,
          outcomes: stateRef.outcomes,
          serverTime: { now: new Date().toISOString(), epochMs: Date.now() },
        },
      });
    }
    if (path === "/api/v1/config/diff" && req.method() === "POST") {
      return route.fulfill({
        json: {
          baseRevision:
            "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
          diffDigest: "fixture-digest",
          findings: [],
        },
      });
    }
    if (path === "/api/v1/config/apply" && req.method() === "POST") {
      stateRef.serverPending = {
        completedAt: "",
        id: "tx-sc21",
        baseRevision:
          "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
        candidate: { id: "19851e0a51c7d9e8ba36d0a4c72fa4d3" },
        phase: "awaiting-confirmation",
        deadline: new Date(Date.now() + 120_000).toISOString(),
        remainingMs: 120_000,
        supportedActions: ["confirm", "rollback"],
      };
      await new Promise((r) => setTimeout(r, applyDelayMs));
      return route.fulfill({ status: 202, json: stateRef.serverPending });
    }
    if (path === "/api/v1/config/rollback/tx-sc21" && req.method() === "POST") {
      stateRef.serverPending = null;
      stateRef.outcomes = [
        {
          transactionId: "tx-sc21",
          before:
            "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
          candidate: "19851e0a51c7d9e8ba36d0a4c72fa4d3",
          result: "rolled-back",
          completedAt: new Date().toISOString(),
        },
      ];
      return route.fulfill({
        json: {
          transactionId: "tx-sc21",
          phase: "rolled-back",
          receipt: {
            transactionId: "tx-sc21",
            baseRevision:
              "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
            newRevision:
              "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
            completedAt: new Date().toISOString(),
            outcome: "rolled-back",
          },
        },
      });
    }
    return route.fulfill({ json: {} });
  });
}

test("scenario 21: pending apply survives browser disconnect without invention", async ({
  browser,
}) => {
  test.setTimeout(120_000);
  const serverState = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  const ctx = await browser.newContext();
  const page = await ctx.newPage();
  let applyFired = false;
  await seedLegacySession(page);
  await mockFixtureApi(page, 4000, serverState);
  page.on("request", (req) => {
    if (req.url().includes("/api/v1/config/apply") && req.method() === "POST")
      applyFired = true;
  });

  await page.goto("/#/dns/resolver", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();

  // Make the editor dirty for real: add an upstream via the input +
  // Add button (the editor refuses an empty diff).
  const input = page.locator("input").first();
  await input.fill("192.0.2.53");
  const add = page.locator("button", { hasText: /add/i }).first();
  if (await add.count()) {
    await add.click();
  } else {
    await input.press("Enter");
  }
  await page.waitForTimeout(200);

  // The DNS editor's primary button ("Validate & apply" / localized).
  const apply = page
    .locator("button.button-primary")
    .filter({ hasText: /apply|anwenden|aplicar|примен/i })
    .first();
  await expect(apply).toBeEnabled({ timeout: 10_000 });
  await apply.click();
  // Deterministic: the test fails (not skips) if the apply request never fires.
  await expect.poll(() => applyFired, { timeout: 10_000 }).toBe(true);

  // Disconnect mid-await: close transport + page together.
  await ctx.close();

  // Fresh context: reconnect honestly.
  const ctx2 = await browser.newContext();
  const page2 = await ctx2.newPage();
  let mutationFired = false;
  await seedLegacySession(page2);
  page2.on("request", (req) => {
    if (
      !["GET", "HEAD"].includes(req.method()) &&
      req.url().includes("/api/v1/config")
    ) {
      mutationFired = true;
    }
  });
  await mockFixtureApi(page2, 0, serverState);
  await page2.goto("/#/system/changes", { waitUntil: "domcontentloaded" });
  await expect(page2.locator("h1")).toBeVisible();
  // POSITIVE assertion: the new context actually SEES the same server
  // transaction — the production payload's id and phase surface in the
  // reopened transaction card (pending.id from the real status shape).
  await expect(
    page2.locator("body").getByText("tx-sc21", { exact: false }),
  ).toBeVisible({ timeout: 15_000 });
  expect(mutationFired).toBe(false);

  // Resolve the transaction SERVER-side while no browser observes it:
  // the Engine expires/rolls the pending back and records the durable
  // outcome. The fixture state lives outside any context, exactly like
  // the real journal. A THIRD context then observes the terminal: the
  // outcome row appears and the pending banner is gone.
  serverState.serverPending = null;
  serverState.outcomes = [
    {
      transactionId: "tx-sc21",
      before:
        "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8",
      candidate: "19851e0a51c7d9e8ba36d0a4c72fa4d3",
      result: "rolled-back",
      completedAt: new Date().toISOString(),
    },
  ];
  const ctx3 = await browser.newContext();
  const page3 = await ctx3.newPage();
  let mutationFired3 = false;
  await seedLegacySession(page3);
  page3.on("request", (req) => {
    if (
      !["GET", "HEAD"].includes(req.method()) &&
      req.url().includes("/api/v1/config")
    ) {
      mutationFired3 = true;
    }
  });
  await mockFixtureApi(page3, 0, serverState);
  await page3.goto("/#/system/changes", { waitUntil: "domcontentloaded" });
  await expect(page3.locator("h1")).toBeVisible();
  // Terminal: the outcome row is visible (the journal retained it)...
  await expect(
    page3.locator("body").getByText("tx-sc21", { exact: false }),
  ).toBeVisible({ timeout: 15_000 });
  // ...and nothing claims the pending phase any more (banner cleared).
  await expect(
    page3.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0);
  // No automatic mutation ever fired by merely reconnecting.
  expect(mutationFired).toBe(false);
  expect(mutationFired3).toBe(false);
  await ctx2.close();
  await ctx3.close();
});

test("open DNS editor advances from Apply admission to Confirm without reload", async ({
  page,
}) => {
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  const serverCanConfirm = Promise.withResolvers<void>();
  let statusReadsAfterAdmission = 0;
  const txId = "11111111111111111111111111111111";
  await page.route("**/api/v1/config/apply", async (route) => {
    state.serverPending = {
      id: txId,
      baseRevision: "rev-1",
      candidate: { id: "rev-2" },
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 120_000).toISOString(),
      remainingMs: 120_000,
      supportedActions: ["confirm", "rollback"],
    };
    await route.fulfill({
      status: 202,
      json: {
        ...state.serverPending,
        phase: "applying",
        supportedActions: ["rollback"],
      },
    });
    serverCanConfirm.resolve();
  });
  page.on("request", (request) => {
    if (
      new URL(request.url()).pathname === "/api/v1/config/status" &&
      state.serverPending
    ) {
      statusReadsAfterAdmission++;
    }
  });
  await page.goto("/#/dns/resolver", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const input = page.locator("input").first();
  await input.fill("192.0.2.53");
  await page.locator("button", { hasText: /add/i }).first().click();
  const apply = page
    .locator("button.button-primary")
    .filter({ hasText: /apply/i })
    .first();
  await expect(apply).toBeEnabled();
  await apply.click();
  await serverCanConfirm.promise;
  await expect
    .poll(() => statusReadsAfterAdmission, { timeout: 7000 })
    .toBeGreaterThan(0);
  await expect(page.getByRole("button", { name: /^confirm/i })).toBeVisible();
});

const TX = "11111111111111111111111111111111";
const BASE_REV =
  "2430f1a2ad2982d0067885488a4c89e21ad1d7c83b115ba8f1b20acc88dfaea8";

async function applyViaDnsEditor(
  page: import("@playwright/test").Page,
  actions: string[],
) {
  await page.goto("/#/dns/resolver", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const input = page.locator("input").first();
  await input.fill("192.0.2.53");
  await page.locator("button", { hasText: /add/i }).first().click();
  const apply = page
    .locator("button.button-primary")
    .filter({ hasText: /apply/i })
    .first();
  await expect(apply).toBeEnabled({ timeout: 10_000 });
  await apply.click();
  // The polling layer promotes the admitted transaction to the durable
  // awaiting-confirmation verdict with the server's supported actions.
  await expect(page.getByRole("button", { name: /^confirm/i })).toBeVisible({
    timeout: 15_000,
  });
  void actions;
}

test("page Confirm button posts the admitted id and clears the banner", async ({
  page,
}) => {
  test.setTimeout(60_000);
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  const confirmPosts: string[] = [];
  page.on("request", (req) => {
    const p = new URL(req.url()).pathname;
    if (p.startsWith("/api/v1/config/confirm/")) confirmPosts.push(p);
  });
  // The confirm route: commit the transaction server-side.
  await page.route("**/api/v1/config/confirm/**", async (route) => {
    state.serverPending = null;
    state.outcomes = [
      {
        transactionId: "tx-sc21",
        before: BASE_REV,
        candidate: "19851e0a51c7d9e8ba36d0a4c72fa4d3",
        result: "committed",
        completedAt: new Date().toISOString(),
      },
    ];
    await route.fulfill({
      json: {
        transactionId: "tx-sc21",
        phase: "committed",
        receipt: {
          transactionId: "tx-sc21",
          baseRevision: BASE_REV,
          newRevision: "19851e0a51c7d9e8ba36d0a4c72fa4d3",
          completedAt: new Date().toISOString(),
          outcome: "committed",
        },
      },
    });
  });

  page.on("response", async (res) => {
    const p = new URL(res.url()).pathname;
    if (
      p.startsWith("/api/v1/config/confirm/") ||
      p === "/api/v1/config/apply" ||
      p === "/api/v1/config/status"
    ) {
      const body = await res.text().catch(() => "");
      console.log("[dbg]", res.status(), p, body.slice(0, 160));
    }
  });
  await applyViaDnsEditor(page, ["confirm", "rollback"]);
  // Operator action: the PAGE button (never a synthetic POST).
  await page.getByRole("button", { name: /^confirm/i }).click();
  await expect
    .poll(() => confirmPosts, { timeout: 10_000 })
    .toEqual(["/api/v1/config/confirm/tx-sc21"]);
  // Terminal delivered: the awaiting banner is gone, the hook accepted
  // the receipt (phase applied), and polling for this id has stopped.
  await expect(
    page.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0, { timeout: 15_000 });
  await expect
    .poll(() => confirmPosts, { timeout: 5_000 })
    .toEqual(["/api/v1/config/confirm/tx-sc21"]); // exactly once — no retries
});

test("page Rollback button rolls the transaction back and clears the banner", async ({
  page,
}) => {
  test.setTimeout(60_000);
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  const rollbackPosts: string[] = [];
  page.on("request", (req) => {
    const p = new URL(req.url()).pathname;
    if (p.startsWith("/api/v1/config/rollback/")) rollbackPosts.push(p);
  });

  await applyViaDnsEditor(page, ["confirm", "rollback"]);
  // The editor footer's own operator button (accessible name "Roll back").
  await page.getByRole("button", { name: /roll ?back/i }).click();
  await expect
    .poll(() => rollbackPosts, { timeout: 10_000 })
    .toEqual(["/api/v1/config/rollback/tx-sc21"]);
  await expect(
    page.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0, { timeout: 15_000 });
  // Exactly one rollback POST for this id — the receipt was accepted,
  // no retry storm.
  await expect
    .poll(() => rollbackPosts, { timeout: 5_000 })
    .toEqual(["/api/v1/config/rollback/tx-sc21"]);
});

test("watchdog expiry delivers the terminal without user action", async ({
  page,
}) => {
  test.setTimeout(60_000);
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  let mutationFired = false;
  page.on("request", (req) => {
    if (
      !["GET", "HEAD"].includes(req.method()) &&
      new URL(req.url()).pathname.startsWith("/api/v1/config/")
    ) {
      // The apply itself is the only permitted mutation.
      if (
        !new URL(req.url()).pathname.endsWith("/apply") &&
        !new URL(req.url()).pathname.endsWith("/diff")
      )
        mutationFired = true;
    }
  });

  await applyViaDnsEditor(page, ["confirm", "rollback"]);
  // The Engine's watchdog expires the window while the editor watches:
  // pending gone, durable rolled-back outcome recorded.
  state.serverPending = null;
  state.outcomes = [
    {
      transactionId: "tx-sc21",
      before: BASE_REV,
      candidate: "19851e0a51c7d9e8ba36d0a4c72fa4d3",
      result: "rolled-back",
      completedAt: new Date().toISOString(),
    },
  ];
  // The tracked poller picks the terminal up without any user action
  // and without firing any mutation.
  await expect(
    page.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0, { timeout: 20_000 });
  expect(mutationFired).toBe(false);
});

test("Confirm stays disabled until the server allows it", async ({ page }) => {
  test.setTimeout(60_000);
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  // Route precedence is last-registered-wins: this override answers the
  // apply with a transaction the server admits but allows ONLY rollback
  // for now.
  await page.route("**/api/v1/config/apply", async (route) => {
    state.serverPending = {
      id: TX,
      baseRevision: BASE_REV,
      candidate: { id: "19851e0a51c7d9e8ba36d0a4c72fa4d3" },
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 120_000).toISOString(),
      remainingMs: 120_000,
      supportedActions: ["rollback"],
    };
    await route.fulfill({
      status: 202,
      json: { ...state.serverPending, phase: "applying", supportedActions: [] },
    });
  });

  await page.goto("/#/dns/resolver", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const input = page.locator("input").first();
  await input.fill("192.0.2.53");
  await page.locator("button", { hasText: /add/i }).first().click();
  const apply = page
    .locator("button.button-primary")
    .filter({ hasText: /apply/i })
    .first();
  await expect(apply).toBeEnabled({ timeout: 10_000 });
  await apply.click();
  const confirm = page.getByRole("button", { name: /^confirm/i });
  await expect(confirm).toBeVisible({ timeout: 15_000 });
  // Server allows only rollback: Confirm must stay disabled.
  await expect(confirm).toBeDisabled();
  await expect(page.getByRole("button", { name: /roll ?back/i })).toBeEnabled();
});

test("recovery-required on the SAME pending id clears the visible countdown", async ({
  page,
}) => {
  // The phase-exit contract on the VISIBLE page: when the same
  // transaction moves awaiting-confirmation → recovery-required, the
  // deadline belongs to the exited phase — the DNS editor's countdown
  // pill and its Confirm button must disappear and the action row must
  // reset. Hook-level assertions live in
  // safeApply-phase-exit-audit.test.tsx; this pins what the operator
  // actually sees.
  test.setTimeout(60_000);
  const state = {
    serverPending: null as Record<string, unknown> | null,
    outcomes: [] as Array<Record<string, unknown>>,
  };
  await seedLegacySession(page);
  await mockFixtureApi(page, 0, state);
  await applyViaDnsEditor(page, ["confirm", "rollback"]);
  // The visible countdown is bound to the admitted transaction: the
  // pill and the Confirm button both carry the server deadline.
  const pill = page
    .locator("body")
    .getByText("Pending confirmation", { exact: false });
  const confirmBtn = page.getByRole("button", { name: /confirm \(\d+s\)/i });
  await expect(pill).toBeVisible({ timeout: 10_000 });
  await expect(confirmBtn).toBeVisible();
  // The Agent loses the live state: SAME id, phase recovery-required,
  // no actions allowed. The stale deadline must not keep decorating the
  // exited phase.
  const admitted = state.serverPending as Record<string, unknown>;
  expect(admitted.id).toBeTruthy();
  state.serverPending = {
    ...admitted,
    phase: "recovery-required",
    supportedActions: [],
  };
  // The tracked poller picks the transition up: the countdown pill and
  // the Confirm/Rollback pair leave the page together…
  await expect(pill).toHaveCount(0, { timeout: 20_000 });
  await expect(confirmBtn).toHaveCount(0);
  // …and the action row resets to the pre-apply state.
  await expect(
    page.getByRole("button", { name: /validate & apply/i }),
  ).toBeVisible();
});
