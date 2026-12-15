/**
 * Installed Priority A: through the page buttons, an FRR-backed edit
 * (route.map stanza) must reach the pending phase, the operator's
 * Confirm must commit durably, a second change must roll back through
 * the page, and a third must expire with the browser closed. The
 * backend transaction is the agent's FRR journal (GET /api/v1/frr);
 * the buttons post the SERVER id. Strict admission: unique per-run
 * stanza names, no foreign-pending resolution.
 */
import {
  test,
  expect,
  type APIResponse,
  type Page,
  type Route,
} from "@playwright/test";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const APPLY = process.env.DUCKOS_LIVE_APPLY === "1";

test.skip(
  !BASE || !APPLY || !LIVE_USER,
  "live FRR tx gate needs DUCKOS_LIVE_URL, DUCKOS_LIVE_APPLY=1 and DUCKOS_LIVE_USER",
);

const RUN = crypto.randomUUID().replaceAll("-", "").slice(0, 16);
const NAME = `rm-live-${RUN}`;

async function login(page: Page): Promise<string> {
  await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
  const pw = page.locator('input[type="password"]').first();
  await pw.waitFor({ state: "visible", timeout: 20_000 });
  const uf = page
    .locator('input[name="username"], input[autocomplete="username"]')
    .first();
  if (await uf.count()) await uf.fill(LIVE_USER);
  await pw.fill(LIVE_PASSWORD);
  await page.keyboard.press("Enter");
  await page
    .locator("main h1")
    .filter({ hasNotText: "Welcome back" })
    .first()
    .waitFor({ state: "visible", timeout: 20_000 });
  await page
    .waitForLoadState("networkidle", { timeout: 20_000 })
    .catch(() => {});
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  expect(token).not.toBe("");
  return token;
}

type FrrSnapshot = {
  config: { routeMaps?: Array<{ name: string; seq: number }> };
  transaction: {
    wired: boolean;
    recoveryRequired?: boolean;
    pending: boolean;
    pendingID: string;
    pendingPhase: string;
    outcomes: Array<{ id: string; result: string }>;
  };
};

async function snapshot(page: Page, token: string): Promise<FrrSnapshot> {
  const r = await page.request.get(BASE + "/api/v1/frr", {
    headers: { Authorization: `Bearer ${token}` },
  });
  expect(r.status()).toBe(200);
  const doc = (await r.json()) as FrrSnapshot;
  expect(doc.transaction?.wired).toBe(true);
  expect(doc.transaction.recoveryRequired).not.toBe(true);
  expect(doc.transaction.pendingPhase).not.toBe("recovery-required");
  expect(doc.transaction.pending).toBe(Boolean(doc.transaction.pendingID));
  expect(doc.config).toBeTruthy();
  return doc;
}

async function frrPending(page: Page): Promise<{ id: string; phase: string }> {
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const { transaction } = await snapshot(page, token);
  return { id: transaction.pendingID, phase: transaction.pendingPhase };
}

// Work with the exact unique stanza created by this worker. Earlier runs,
// including names with the same prefix, must survive unchanged.
async function cleanOwn(page: Page, token: string, name: string) {
  const { config, transaction } = await snapshot(page, token);
  expect(transaction.pending).toBe(false);
  const maps = config.routeMaps ?? [];
  const kept = maps.filter((x) => x.name !== name);
  if (kept.length === maps.length) return;
  expect(maps.length - kept.length).toBe(1);
  const headers = {
    Authorization: `Bearer ${token}`,
    "Content-Type": "application/json",
  };
  const ap = await page.request.post(BASE + "/api/v1/frr/apply", {
    headers,
    data: { ...config, routeMaps: kept, reason: "withdraw own test stanza" },
  });
  expect(ap.status()).toBe(200);
  const id = (await ap.json()).transaction?.id;
  expect(id).toBeTruthy();
  const cf = await page.request.post(BASE + "/api/v1/frr/confirm", {
    headers,
    data: { id },
  });
  expect(cf.status()).toBe(200);
  const after = await snapshot(page, token);
  expect(after.transaction.pending).toBe(false);
  expect(after.transaction.outcomes.find((o) => o.id === id)?.result).toBe(
    "committed",
  );
  expect(after.config.routeMaps ?? []).toEqual(kept);
}

async function openCreate(page: Page) {
  await page.goto(BASE + "/#/routing/filters", {
    waitUntil: "domcontentloaded",
  });
  await page.reload({ waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible({ timeout: 30_000 });
  const createBtn = page
    .locator("main button")
    .filter({ hasText: /^create/i })
    .first();
  for (let i = 0; i < 5; i++) {
    if ((await createBtn.count()) > 0) break;
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.waitForTimeout(1200);
  }
  await expect(createBtn).toBeVisible({ timeout: 30_000 });
  await createBtn.click();
  const name = page.locator('main input[aria-label="Map name"]');
  await name.waitFor({ state: "visible", timeout: 15_000 });
  return name;
}

async function fillAndApply(
  page: Page,
  applyBtn: ReturnType<Page["locator"]>,
  seq: number,
) {
  await page.locator('main input[aria-label="Map name"]').fill(NAME);
  await page
    .locator('main select[aria-label="Map action"]')
    .selectOption("permit");
  await page
    .locator('main input[aria-label="Match prefix list"]')
    .fill(`pl-${RUN}`);
  await page
    .locator('main input[aria-label="Set clause"]')
    .fill(`metric ${100 + seq}`);
  await expect(applyBtn).toBeEnabled({ timeout: 15_000 });
  // Click schedules an async GET/merge before POST. A reload at the
  // click boundary can cancel that GET before Apply ever reaches FRR.
  const [receipt] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.url() === BASE + "/api/v1/frr/apply" &&
        r.request().method() === "POST",
      { timeout: 90_000 },
    ),
    applyBtn.click(),
  ]);
  expect(receipt.status()).toBe(200);
  const id: string = (await receipt.json()).transaction?.id;
  expect(id).toBeTruthy();
  await expect
    .poll(() => frrPending(page), { timeout: 30_000 })
    .toEqual({ id, phase: "awaiting-confirmation" });
  await expect(page.locator("main")).toContainText(
    `FRR transaction ${id.slice(0, 12)}`,
  );
  return id;
}

const confirmThroughPage = async (page: Page) => {
  const confirmBtn = page.locator('[data-testid="frr-confirm"]');
  await expect(confirmBtn).toBeVisible({ timeout: 90_000 });
  await confirmBtn.click();
  await expect(
    page
      .locator("body")
      .getByText(/Confirmed — FRR is at the new configuration/i)
      .first(),
  ).toBeVisible({ timeout: 60_000 });
  const p = await frrPending(page);
  expect(p.id).toBe("");
};

test("live: FRR Create → pending → Confirm commits durably", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const { token, applyBtn } = await freshPage(page);
  await openCreate(page);
  await fillAndApply(page, applyBtn, 10);
  await confirmThroughPage(page);
  const cur = await page.request.get(BASE + "/api/v1/frr", {
    headers: { Authorization: `Bearer ${token}` },
  });
  const cfg = (
    (await cur.json()) as {
      config?: { routeMaps?: Array<{ name?: string; seq?: number }> };
    }
  ).config;
  expect(
    (cfg?.routeMaps ?? []).some((x) => x.name === NAME && x.seq === 10),
  ).toBe(true);
  await cleanOwn(page, token, NAME);
});

test("live: FRR Rollback through the page returns the prior state", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const { token, applyBtn } = await freshPage(page);
  await openCreate(page);
  await fillAndApply(page, applyBtn, 20);
  const rollbackBtn = page.locator('[data-testid="frr-rollback"]');
  await expect(rollbackBtn).toBeVisible({ timeout: 90_000 });
  await rollbackBtn.click();
  await expect(
    page
      .locator("body")
      .getByText(/Rolled back — FRR is at the previous configuration/i)
      .first(),
  ).toBeVisible({ timeout: 60_000 });
  const p = await frrPending(page);
  expect(p.id).toBe("");
  const cur = await page.request.get(BASE + "/api/v1/frr", {
    headers: { Authorization: `Bearer ${token}` },
  });
  const cfg = (
    (await cur.json()) as {
      config?: { routeMaps?: Array<{ name?: string }> };
    }
  ).config;
  expect((cfg?.routeMaps ?? []).some((x) => x.name === NAME)).toBe(false);
});

test("live: FRR pending survives reopen (server id), operator rolls back", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const { token, applyBtn } = await freshPage(page);
  const before = await snapshot(page, token);
  await openCreate(page);
  const id = await fillAndApply(page, applyBtn, 30);
  try {
    // openCreate reloads the document and opens a fresh editor.
    await openCreate(page);
    expect(await frrPending(page)).toEqual({
      id,
      phase: "awaiting-confirmation",
    });
    await expect(page.locator("main")).toContainText(
      `FRR transaction ${id.slice(0, 12)}`,
    );
    const [rollback] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url() === BASE + "/api/v1/frr/rollback" &&
          r.request().method() === "POST",
      ),
      page.getByTestId("frr-rollback").click(),
    ]);
    expect(rollback.request().postDataJSON().id).toBe(id);
    expect(rollback.status()).toBe(200);
    await expect(page.locator("main")).toContainText(
      /Rolled back — FRR is at the previous configuration/i,
    );
    const after = await snapshot(page, token);
    expect(after.transaction.pending).toBe(false);
    expect(after.transaction.outcomes.find((o) => o.id === id)?.result).toBe(
      "rolled-back",
    );
    expect(after.config).toEqual(before.config);
  } finally {
    const current = await snapshot(page, token);
    if (current.transaction.pendingID === id) {
      const cleanup = await page.request.post(BASE + "/api/v1/frr/rollback", {
        headers: { Authorization: `Bearer ${token}` },
        data: { id },
      });
      expect(cleanup.status()).toBe(200);
    }
  }
});

async function freshPage(page: Page): Promise<{
  token: string;
  applyBtn: ReturnType<Page["locator"]>;
}> {
  const token = await login(page);
  {
    const p = await frrPending(page);
    test.skip(
      p.id !== "",
      `an FRR transaction is already pending (${p.id.slice(0, 12)}) — refusing before any effect`,
    );
    const { config } = await snapshot(page, token);
    expect(
      (config.routeMaps ?? []).some(
        (x) => x.name === NAME || x.name === NAME + "b",
      ),
    ).toBe(false);
  }
  const applyBtn = page
    .locator("main button")
    .filter({ hasText: /validate & apply/i })
    .first();
  return { token, applyBtn };
}

// ---------------------------------------------------------------------------
// Outcome honesty + second session (outputs/codex-handoff-bdfbf9a-reaccept
// START-HERE item 4): another session's Confirm must land on the first
// page as the SERVER-PROVEN outcome (never as an invented auto-rollback),
// the expiry window must land as the proven outcome, and a pending must
// be confirmable from a second browser session.
// ---------------------------------------------------------------------------

test("live: a second session confirms; the first page follows on its own", async ({
  page,
  browser,
}) => {
  test.setTimeout(600_000);
  const { token, applyBtn } = await freshPage(page);
  await openCreate(page);
  await fillAndApply(page, applyBtn, 40);
  // Session 1 holds the pending open; session 2 logs in separately.
  const ctx2 = await browser.newContext();
  const page2 = await ctx2.newPage();
  const token2 = await login(page2);
  expect(token2).not.toBe(token);
  // Session 2 sees the reopened durable pending with the SERVER id.
  // The Confirm affordance lives in the route-map editor dialog, so
  // session 2 opens the same editor; its shell mounts, reads the
  // authoritative status and adopts the durable pending.
  await openCreate(page2);
  const confirm2 = page2.locator('[data-testid="frr-confirm"]');
  await expect(confirm2).toBeVisible({ timeout: 90_000 });
  await confirm2.click();
  await expect(
    page2
      .locator("body")
      .getByText(/Confirmed — FRR is at the new configuration/i)
      .first(),
  ).toBeVisible({ timeout: 60_000 });
  // Session 1's page follows WITHOUT user action: the bounded poll
  // lands the server-proven outcome — "Confirmed", never an invented
  // auto-rollback.
  await expect(
    page
      .locator("body")
      .getByText(/Confirmed — FRR is at the new configuration/i)
      .first(),
  ).toBeVisible({ timeout: 60_000 });
  await expect(
    page
      .locator("body")
      .getByText(/rolled\s?back automatically/i)
      .first(),
  ).toHaveCount(0);
  await ctx2.close();
  await cleanOwn(page, token, NAME);
});

test("live: the expiry window lands on the page as the proven outcome", async ({
  page,
}) => {
  test.setTimeout(560_000);
  const { token, applyBtn } = await freshPage(page);
  await openCreate(page);
  await fillAndApply(page, applyBtn, 50);
  // The window closes: the page shows the closed window awaiting the
  // proven outcome — no invented rollback claim.
  await expect(
    page
      .locator("body")
      .getByText(/confirm window closed/i)
      .first(),
  ).toBeVisible({ timeout: 360_000 });
  await expect(
    page
      .locator("body")
      .getByText(/rolled\s?back automatically/i)
      .first(),
  ).toHaveCount(0);
  // The window's proven outcome lands by itself (bounded poll).
  await expect(
    page
      .locator("body")
      .getByText(/Rolled back — FRR is at the previous configuration/i)
      .first(),
  ).toBeVisible({ timeout: 180_000 });
  const p = await frrPending(page);
  expect(p.id).toBe("");
});

// ---------------------------------------------------------------------------
// Status ordering (outputs/codex-handoff-8ddb19c-reaccept START-HERE
// item 5): the delayed response of a status read that observed the
// OLDER pending arrives after the journal already moved to a NEWER
// pending (another session rolled the first one back and applied its
// own). With the REAL hook on the installed product the page must keep
// the newer SERVER id and its actions: Confirm posts the newer id,
// never the already-replaced one. The delayed responses are the real
// server's answers, held in the page's network path and delivered
// late; the server-side transition goes through the public API.
// ---------------------------------------------------------------------------

test("live: a delayed status response cannot displace the newer pending", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const { token, applyBtn } = await freshPage(page);
  const headers = {
    Authorization: `Bearer ${token}`,
    "Content-Type": "application/json",
  };
  // The page's own stanza (captured from its apply body) seeds the
  // newer pending: the same shape, a unique name of this run. The
  // apply POST leaves after the click (the editor reads the current
  // config first), so the interception stays until the body arrived.
  const captured: { stanza?: Record<string, unknown> } = {};
  let applySeen: () => void = () => {};
  const applyCaptured = new Promise<void>((resolve) => {
    applySeen = resolve;
  });
  const applyRoute = /\/api\/v1\/frr\/apply$/;
  await page.route(applyRoute, async (route) => {
    const body = route.request().postDataJSON() as {
      routeMaps?: Array<Record<string, unknown>>;
    };
    captured.stanza = (body.routeMaps ?? []).find((r) => r.name === NAME);
    applySeen();
    await route.continue();
  });
  await openCreate(page);
  await fillAndApply(page, applyBtn, 60);
  await applyCaptured;
  await page.unroute(applyRoute);
  await expect(page.locator("main")).toContainText(/awaiting confirmation/i, {
    timeout: 90_000,
  });
  const older = await frrPending(page);
  expect(older.id, "the page's apply must be the pending").not.toBe("");
  await expect(page.locator("main")).toContainText(
    `FRR transaction ${older.id.slice(0, 12)}`,
  );

  // Status reads of the page. "hold-old": every read is answered by
  // the REAL server and the answer held in flight (the journal still
  // has the older pending, so each held answer is its snapshot).
  // "pass": reads reach the page. "freeze": nothing lands until the
  // delayed answers arrived — otherwise the bounded poll would re-read
  // the newer pending within 5 s and hide a stale flip.
  let mode: "hold-old" | "pass" | "freeze" = "hold-old";
  const held: Array<{ route: Route; response: APIResponse }> = [];
  const frozen: Route[] = [];
  const statusRoute = /\/api\/v1\/frr$/;
  await page.route(statusRoute, async (route) => {
    if (route.request().method() !== "GET" || mode === "pass") {
      return route.continue();
    }
    if (mode === "freeze") {
      frozen.push(route);
      return;
    }
    held.push({ route, response: await route.fetch() });
  });
  let newer = "";
  try {
    // The editor carries two hook instances (the page's and the shell
    // fallback) and both poll: wait until each holds a snapshot of
    // the older pending, so the rendered one is guaranteed to receive
    // a delayed stale answer.
    await expect
      .poll(() => held.length, { timeout: 20_000 })
      .toBeGreaterThanOrEqual(2);
    // Another session replaces the pending: rollback, then its own
    // apply (public API, unique stanza of this run).
    mode = "pass";
    const rolled = await page.request.post(`${BASE}/api/v1/frr/rollback`, {
      headers,
      data: { id: older.id },
    });
    expect(rolled.status()).toBe(200);
    const cur = await page.request.get(`${BASE}/api/v1/frr`, { headers });
    const cfg = ((await cur.json()) as { config?: Record<string, unknown> })
      .config;
    const stanza = captured.stanza;
    if (!stanza) {
      throw new Error("the page's apply body carries the stanza");
    }
    const applied = await page.request.post(`${BASE}/api/v1/frr/apply`, {
      headers,
      data: {
        ...(cfg ?? {}),
        routeMaps: [
          ...((cfg?.routeMaps as Array<Record<string, unknown>>) ?? []),
          { ...stanza, name: `${NAME}b` },
        ],
        reason: "second session: the newer pending",
      },
    });
    expect(applied.status()).toBe(200);
    newer =
      (
        (await applied.json()) as {
          transaction?: { id?: string };
        }
      ).transaction?.id ?? "";
    expect(newer).toBeTruthy();
    expect(newer).not.toBe(older.id);
    // The poll lands the newer pending first.
    await expect(page.locator("main")).toContainText(
      `FRR transaction ${newer.slice(0, 12)}`,
      { timeout: 20_000 },
    );
    // The delayed answers (snapshots of the older pending) arrive
    // LAST; the DOM is read only after the page received each of them,
    // as a plain snapshot (a retrying locator assertion could wait out
    // a stale flip until the next poll heals it).
    mode = "freeze";
    for (const h of held) {
      const delivered = page.waitForResponse(
        (r) => statusRoute.test(r.url()) && r.request().method() === "GET",
      );
      await h.route.fulfill({ response: h.response });
      await delivered;
    }
    await page.waitForTimeout(500);
    const banner = await page.locator("main").innerText();
    expect(banner).toContain(`FRR transaction ${newer.slice(0, 12)}`);
    expect(banner).not.toContain(`FRR transaction ${older.id.slice(0, 12)}`);
    // The newer id keeps its actions: Confirm acts on it.
    const posted: string[] = [];
    const confirmRoute = /\/api\/v1\/frr\/confirm$/;
    await page.route(confirmRoute, async (route) => {
      posted.push((route.request().postDataJSON() as { id?: string }).id ?? "");
      await route.continue();
    });
    const confirmBtn = page.locator('[data-testid="frr-confirm"]');
    await expect(confirmBtn).toBeEnabled();
    await confirmBtn.click();
    await expect(
      page
        .locator("body")
        .getByText(/Confirmed — FRR is at the new configuration/i)
        .first(),
    ).toBeVisible({ timeout: 60_000 });
    expect(posted).toEqual([newer]);
    await page.unroute(confirmRoute);
    // Server truth: the newer pending committed, the older one rolled
    // back, nothing pending.
    mode = "pass";
    const after = await page.request.get(`${BASE}/api/v1/frr`, { headers });
    const tx = (
      (await after.json()) as {
        transaction?: {
          pending?: boolean;
          outcomes?: Array<{ id: string; result: string }>;
        };
      }
    ).transaction;
    expect(tx?.pending).toBe(false);
    expect(tx?.outcomes?.find((o) => o.id === newer)?.result).toBe("committed");
    expect(tx?.outcomes?.find((o) => o.id === older.id)?.result).toBe(
      "rolled-back",
    );
  } finally {
    // Release everything the freeze held, then clean up own objects
    // through the regular channels. Only THIS test's pendings are ever
    // resolved — a foreign pending is left alone.
    mode = "pass";
    for (const route of frozen) {
      try {
        await route.fulfill({ response: await route.fetch() });
      } catch {
        // the page moved on — nothing to release
      }
    }
    await page.unrouteAll({ behavior: "ignoreErrors" }).catch(() => {});
    const status = await page.request.get(`${BASE}/api/v1/frr`, { headers });
    const doc = (await status.json()) as {
      transaction?: { pendingID?: string };
    };
    const pending = doc.transaction?.pendingID ?? "";
    if (pending !== "" && (pending === newer || pending === older.id)) {
      await page.request.post(`${BASE}/api/v1/frr/rollback`, {
        headers,
        data: { id: pending },
      });
    }
    await cleanOwn(page, token, NAME + "b");
  }
});
