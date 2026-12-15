/**
 * Live QoS plan-generator path on P067 (qos-design.md implemented):
 * UI input (link + rate) → Generate preview (the engine renders the tc
 * plan over the committed classes) → Apply → the pending/confirm
 * window the page already owns → Confirm → the durable readback
 * (/api/v1/qos configured) → Rollback → the schedule is withdrawn.
 * The dedicated test interface is eth2 (the managed LAN, in the tc
 * launcher's ownership). Strict terminals: the apply must reach
 * awaiting-confirmation server-side before the confirm; the durable
 * states are the evidence, never page text alone.
 */
import { test, expect, type Page } from "@playwright/test";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const APPLY = process.env.DUCKOS_LIVE_APPLY === "1";

test.skip(
  !BASE || !APPLY || !LIVE_USER,
  "live QoS gate needs DUCKOS_LIVE_URL, DUCKOS_LIVE_APPLY=1 and DUCKOS_LIVE_USER",
);

const LINK = "eth2";
const RATE_MBPS = "90"; // reversible lab value on the dedicated interface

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

async function qosStatus(
  page: Page,
): Promise<{ hasShapers?: number; pending?: { awaitingConfirm?: boolean } }> {
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const r = await page.request.get(BASE + "/api/v1/qos", {
    headers: { Authorization: `Bearer ${token}` },
  });
  return (await r.json()) as {
    hasShapers?: number;
    pending?: { awaitingConfirm?: boolean };
  };
}

test("live: QoS plan generator renders, applies and rolls back on eth2", async ({
  page,
}) => {
  test.setTimeout(480_000);
  const token = await login(page);

  // Prestate: no QoS schedule configured, no pending transaction on
  // the config surface (a stale one would hold the page phase).
  {
    const st = await page.request.get(BASE + "/api/v1/config/status", {
      headers: { Authorization: `Bearer ${token}` },
    });
    const p = ((await st.json()) as { pending?: { id?: string } }).pending;
    test.skip(
      !!p?.id,
      "a config transaction is pending — resolve it before the QoS run",
    );
  }

  await page.goto(BASE + "/#/routing/qos", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible({ timeout: 20_000 });

  // The generator inputs: link + rate, then the preview.
  const linkInput = page.locator('input[aria-label="QoS link"]');
  await linkInput.waitFor({ state: "visible", timeout: 20_000 });
  await linkInput.fill(LINK);
  await page.locator('input[aria-label="QoS rate Mbps"]').fill(RATE_MBPS);
  await page.locator('[data-testid="qos-generate"]').click();
  // The preview: the plan steps count is rendered before any apply.
  await expect(page.locator('[data-testid="qos-apply-generated"]')).toBeVisible(
    {
      timeout: 30_000,
    },
  );

  // Apply the generated plan.
  await page.locator('[data-testid="qos-apply-generated"]').click();

  // STRICT: the QoS transaction reaches awaiting-confirmation
  // server-side (the /api/v1/qos pending view) before the confirm.
  let awaiting = false;
  for (let i = 0; i < 60; i++) {
    const st = await qosStatus(page);
    if (st.pending?.awaitingConfirm) {
      awaiting = true;
      break;
    }
    await page.waitForTimeout(500);
  }
  expect(awaiting, "the QoS transaction must await confirmation").toBe(true);

  // Confirm through the page.
  const confirmBtn = page.locator('[data-testid="qos-confirm"]');
  await expect(confirmBtn).toBeVisible({ timeout: 30_000 });
  await confirmBtn.click();

  // Durable readback: the schedule is configured.
  // The API's committed-schedule evidence is hasShapers (the /api/v1/qos
  // status carries no "configured" field — the tc-owning shaper count is
  // the truthful readback).
  let configured = false;
  for (let i = 0; i < 60; i++) {
    const st = await qosStatus(page);
    if ((st.hasShapers ?? 0) > 0) {
      configured = true;
      break;
    }
    await page.waitForTimeout(500);
  }
  expect(configured, "the committed schedule must read hasShapers > 0").toBe(
    true,
  );

  // Rollback through the page and verify the withdrawn state. The
  // page's own state loads on mount — the operator refreshes to see
  // the committed schedule.
  await page.reload({ waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible({ timeout: 20_000 });
  const rollbackBtn = page.locator('[data-testid="qos-rollback"]');
  await expect(rollbackBtn).toBeVisible({ timeout: 30_000 });
  await rollbackBtn.click();
  // The rollback is ALSO a pending transaction with its own
  // confirmation window (the effects of the withdrawal are live; the
  // operator confirms the return). Confirm it like the apply.
  let rbAwaiting = false;
  for (let i = 0; i < 60; i++) {
    const st = await qosStatus(page);
    if (st.pending?.awaitingConfirm) {
      rbAwaiting = true;
      break;
    }
    await page.waitForTimeout(500);
  }
  expect(rbAwaiting, "the rollback must await its confirmation").toBe(true);
  const confirmRb = page.locator('[data-testid="qos-confirm"]');
  await expect(confirmRb).toBeVisible({ timeout: 30_000 });
  await confirmRb.click();
  let withdrawn = false;
  for (let i = 0; i < 60; i++) {
    const st = await qosStatus(page);
    if ((st.hasShapers ?? 0) === 0 && !st.pending?.awaitingConfirm) {
      withdrawn = true;
      break;
    }
    await page.waitForTimeout(500);
  }
  expect(withdrawn, "the rollback must withdraw the schedule").toBe(true);
});
