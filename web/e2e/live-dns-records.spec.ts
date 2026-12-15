/**
 * Live DNS record lifecycle through the operator's page (the resolver
 * editor owns the dns.zone records): create → the durable committed
 * config carries the record → rename (the page's atomic remove+add of
 * the row in ONE Safe Apply) → query the committed state → delete →
 * absence with the NEIGHBOR record preserved. Every apply must reach
 * awaiting-confirmation server-side and be confirmed to committed;
 * the durable /api/v1/config/current readback is the evidence — the
 * page's own "committed" words also decorate OLD history rows (live
 * witness of that false positive).
 *
 * The real-client resolve witness happens in the operator run against
 * the created record (the serving chain proof, journaled).
 *
 * Old state: the adapter refused every DNS delta and /api/v1/dns/zones
 * answered 404 — the page had no commit path at all (REPORT finding 6).
 */
import { test, expect, type Page } from "@playwright/test";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const APPLY = process.env.DUCKOS_LIVE_APPLY === "1";

test.skip(
  !BASE || !APPLY || !LIVE_USER,
  "live DNS gate needs DUCKOS_LIVE_URL, DUCKOS_LIVE_APPLY=1 and DUCKOS_LIVE_USER",
);

// TEST-NET-3 names and addresses: real to the product, meaningless to
// the network. The neighbor is created by this run — the preservation
// checks never delete anything they did not create.
const RUN_TAG = Date.now().toString(36);
const NAME_A = `live-a-${RUN_TAG}.lan`;
const NAME_B = `live-b-${RUN_TAG}.lan`;
const NAME_A2 = `live-a2-${RUN_TAG}.lan`;
const ADDR_A = "192.0.2.41";
const ADDR_A2 = "192.0.2.42";
const ADDR_B = "192.0.2.43";

async function login(page: Page): Promise<string> {
  await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
  const passwordField = page.locator('input[type="password"]').first();
  await passwordField.waitFor({ state: "visible", timeout: 20_000 });
  const uf = page
    .locator('input[name="username"], input[autocomplete="username"]')
    .first();
  if (await uf.count()) await uf.fill(LIVE_USER);
  await passwordField.fill(LIVE_PASSWORD);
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
  expect(token, "session token must exist after login").not.toBe("");
  return token;
}

type CurrentBody = {
  pending?: { id?: string };
  configuration?: {
    dns?: { records?: Array<{ name?: string; address?: string }> };
  };
};

/** status: pending id ("" when none) */
async function pendingId(page: Page): Promise<string> {
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const r = await page.request.get(BASE + "/api/v1/config/status", {
    headers: { Authorization: `Bearer ${token}` },
  });
  const body = (await r.json()) as CurrentBody;
  return body.pending?.id ?? "";
}

/** durable committed records */
async function committedRecords(
  page: Page,
): Promise<Array<{ name: string; address: string }>> {
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const r = await page.request.get(BASE + "/api/v1/config/current", {
    headers: { Authorization: `Bearer ${token}` },
  });
  const body = (await r.json()) as CurrentBody;
  const cfg =
    (body as unknown as { configuration?: CurrentBody["configuration"] })
      .configuration ?? {};
  return (cfg.dns?.records ?? []).map((x) => ({
    name: String(x.name ?? ""),
    address: String(x.address ?? ""),
  }));
}

/** The committed terminal card holds the phase at "applied"; the
 * operator dismisses it with Done to keep editing (live witness: the
 * second add in one session stalled on a disabled Add record). */
const dismissDone = async (page: Page) => {
  // The inline editor's terminal phase holds the inputs disabled until
  // the operator acknowledges it — the page carries a Continue editing
  // affordance (safeApply.reset) for exactly that.
  const cont = page.locator('[data-testid="dns-continue"]').first();
  if ((await cont.count()) > 0) {
    await cont.click();
    await page.waitForTimeout(800);
    return;
  }
  const done = page
    .locator("main button")
    .filter({ hasText: /^done$/i })
    .first();
  if ((await done.count()) > 0) {
    await done.click();
    await page.waitForTimeout(800);
  }
};

test("live: DNS record create → rename → delete preserves the neighbor", async ({
  page,
}) => {
  test.setTimeout(600_000);
  const token = await login(page);

  // Prestate ADMISSion (REPORT finding 6): a pending transaction from
  // another operator is NEVER resolved by this run — the run refuses
  // before any effect. Unique per-run names cannot collide with
  // pre-existing records, so no foreign record is ever touched and no
  // leftover cleanup runs against names the run does not own.
  {
    const pid = await pendingId(page);
    test.skip(
      !!pid,
      `another Safe Apply transaction is pending (${String(pid).slice(0, 8)}) — the run refuses before any effect`,
    );
  }
  const before = await committedRecords(page);
  const neighborCount = before.length;

  await page.goto(BASE + "/#/dns/resolver", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible({ timeout: 20_000 });
  await page.waitForTimeout(2500);

  // Self-healing prestate: leftovers of an earlier crashed run are
  // removed THROUGH THE PAGE before the run starts (a skip would loop
  // forever — the crash always leaves them).
  const applyBtn0 = page
    .locator("button.button-primary")
    .filter({ hasText: /apply|validate/i })
    .first();
  for (const name of [NAME_A, NAME_B]) {
    const row = page.locator("main tr").filter({ hasText: name }).first();
    if ((await row.count()) === 0) continue;
    await row
      .locator("button")
      .filter({ hasText: /remove/i })
      .click();
    await expect(applyBtn0).toBeEnabled({ timeout: 15_000 });
    await applyBtn0.click();
    let pid = "";
    for (let i = 0; i < 60; i++) {
      pid = await pendingId(page);
      if (pid) break;
      await page.waitForTimeout(500);
    }
    if (pid) {
      // STRICT: wait for the confirm affordance (the phase flips after
      // the pending row appears — an immediate count-check races it).
      const cf = page
        .locator("main button")
        .filter({ hasText: /^confirm/i })
        .first();
      await expect(cf).toBeVisible({ timeout: 60_000 });
      await cf.click();
      for (let i = 0; i < 90; i++) {
        if (!(await committedRecords(page)).some((r) => r.name === name)) break;
        await page.waitForTimeout(750);
      }
    }
    const done = page.locator('[data-testid="dns-continue"]').first();
    if ((await done.count()) > 0) {
      await done.click();
      await page.waitForTimeout(800);
    }
  }

  const nameInput = page.locator('input[placeholder="nas.lan"]');
  const addrInput = page.locator('input[placeholder="10.50.0.20"]');
  const applyBtn = page
    .locator("button.button-primary")
    .filter({ hasText: /apply|validate/i })
    .first();

  /** add a row to the page draft and drive the Safe Apply to committed */
  const addRecordCommitted = async (name: string, address: string) => {
    await nameInput.fill(name);
    await addrInput.fill(address);
    await page
      .locator("button", { hasText: /add record/i })
      .first()
      .click();
    await expect(applyBtn).toBeEnabled({ timeout: 15_000 });
    await applyBtn.click();
    let pid = "";
    for (let i = 0; i < 60; i++) {
      pid = await pendingId(page);
      if (pid) break;
      await page.waitForTimeout(500);
    }
    expect(pid, "the apply must create a transaction").not.toBe("");
    const confirmBtn = page
      .locator("main button")
      .filter({ hasText: /^confirm/i });
    await expect(confirmBtn).toBeVisible({ timeout: 60_000 });
    await confirmBtn.click();
    let ok = false;
    for (let i = 0; i < 120; i++) {
      const records = await committedRecords(page);
      if (records.some((r) => r.name === name)) {
        ok = true;
        break;
      }
      await page.waitForTimeout(750);
    }
    expect(ok, `the durable commit must carry ${name}`).toBe(true);
    await dismissDone(page);
  };

  /** remove the row for `name` from the page draft, apply to committed */
  const removeRecordCommitted = async (name: string) => {
    const row = page.locator("main tr").filter({ hasText: name }).first();
    await row
      .locator("button")
      .filter({ hasText: /remove/i })
      .click();
    await expect(applyBtn).toBeEnabled({ timeout: 15_000 });
    await applyBtn.click();
    let pid = "";
    for (let i = 0; i < 60; i++) {
      pid = await pendingId(page);
      if (pid) break;
      await page.waitForTimeout(500);
    }
    expect(pid, "the remove apply must create a transaction").not.toBe("");
    const confirmBtn = page
      .locator("main button")
      .filter({ hasText: /^confirm/i });
    await expect(confirmBtn).toBeVisible({ timeout: 60_000 });
    await confirmBtn.click();
    let ok = false;
    for (let i = 0; i < 120; i++) {
      const records = await committedRecords(page);
      if (!records.some((r) => r.name === name)) {
        ok = true;
        break;
      }
      await page.waitForTimeout(750);
    }
    expect(ok, `the durable state must drop ${name}`).toBe(true);
    await dismissDone(page);
  };

  try {
    // CREATE record A.
    await addRecordCommitted(NAME_A, ADDR_A);
    // CREATE record B — the neighbor that must survive everything below.
    await addRecordCommitted(NAME_B, ADDR_B);
    let records = await committedRecords(page);
    expect(records.find((r) => r.name === NAME_A)?.address).toBe(ADDR_A);

    // RENAME A: the page's atomic remove+add in ONE Safe Apply — the
    // address stays, the name changes, B is untouched by the diff.
    const rowA = page.locator("main tr").filter({ hasText: NAME_A }).first();
    await rowA
      .locator("button")
      .filter({ hasText: /remove/i })
      .click();
    await nameInput.fill(NAME_A2);
    await addrInput.fill(ADDR_A2);
    await page
      .locator("button", { hasText: /add record/i })
      .first()
      .click();
    await expect(applyBtn).toBeEnabled({ timeout: 15_000 });
    await applyBtn.click();
    let pid = "";
    for (let i = 0; i < 60; i++) {
      pid = await pendingId(page);
      if (pid) break;
      await page.waitForTimeout(500);
    }
    expect(pid, "the rename apply must create a transaction").not.toBe("");
    const confirmRename = page
      .locator("main button")
      .filter({ hasText: /^confirm/i });
    await expect(confirmRename).toBeVisible({ timeout: 60_000 });
    await confirmRename.click();
    let renamed = false;
    for (let i = 0; i < 120; i++) {
      records = await committedRecords(page);
      if (
        records.some((r) => r.name === NAME_A2 && r.address === ADDR_A2) &&
        !records.some((r) => r.name === NAME_A) &&
        records.some((r) => r.name === NAME_B)
      ) {
        renamed = true;
        break;
      }
      await page.waitForTimeout(750);
    }
    expect(
      renamed,
      "the rename must swap the name and preserve the neighbor",
    ).toBe(true);
    await dismissDone(page);

    // DELETE the renamed record; the neighbor stays.
    await removeRecordCommitted(NAME_A2);
    records = await committedRecords(page);
    expect(
      records.some((r) => r.name === NAME_B),
      "the neighbor must survive the delete",
    ).toBe(true);
  } finally {
    // Own-object cleanup: remove the run's neighbor record through the
    // same page path (it exists — the run created it).
    try {
      const rowB = page.locator("main tr").filter({ hasText: NAME_B }).first();
      if ((await rowB.count()) > 0) {
        await rowB
          .locator("button")
          .filter({ hasText: /remove/i })
          .click();
        await expect(applyBtn).toBeEnabled({ timeout: 15_000 });
        await applyBtn.click();
        let pid = "";
        for (let i = 0; i < 90; i++) {
          pid = await pendingId(page);
          if (pid) break;
          await page.waitForTimeout(500);
        }
        if (pid) {
          // STRICT: the confirm affordance follows the pending row;
          // wait for it visibly, click, then poll the durable state.
          const confirmBtn = page
            .locator("main button")
            .filter({ hasText: /^confirm/i })
            .first();
          await expect(confirmBtn).toBeVisible({ timeout: 60_000 });
          await confirmBtn.click();
          for (let i = 0; i < 90; i++) {
            if (!(await committedRecords(page)).some((r) => r.name === NAME_B))
              break;
            await page.waitForTimeout(750);
          }
        } else {
          // No transaction appeared: the removal draft was refused or
          // lost — report the honest state for the final assertions.
          console.log(
            "[dns-records] cleanup: no transaction appeared for",
            NAME_B,
          );
        }
      }
    } catch (e) {
      console.log("[dns-records] cleanup error:", String(e).slice(0, 160));
    }
  }
  const final = await committedRecords(page);
  expect(final.some((r) => r.name === NAME_B)).toBe(false);
  expect(final.length).toBe(neighborCount);
});
