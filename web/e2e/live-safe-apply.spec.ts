/**
 * Real-browser Safe Apply chain against the deployed DuckOS stack
 * (Handler → Engine → Agent → kernel), reached through the operator's
 * tunnel (DUCKOS_LIVE_URL). Unlike live-ui-smoke this spec drives a
 * full transaction: apply → pending → confirm → committed, then an
 * operator rollback with a verified return of the original effect. It
 * runs ONLY through playwright.live.config.ts with DUCKOS_LIVE_APPLY=1 —
 * an explicit operator decision to mutate the target's test parameter.
 *
 * Test parameter discipline (live witness 2026-11-27: this spec once
 * sent the SAME address .22 to BOTH guests and stripped dhcpServer from
 * the eth2 candidate — the stands ended up with duplicate addresses and
 * possible PASS without the claimed action):
 *  - the delta is the eth2 MTU ONLY — no address, no dhcpServer, no
 *    scope change; every other field arrives from the committed config
 *    verbatim, so existing DHCP scopes and addresses must survive;
 *  - the value is per-VM (DUCKOS_LIVE_TEST_MTU, default 1400) — the two
 *    stands never share one reversible parameter again;
 *  - Confirm REQUIRES the awaiting-confirmation phase, a real confirm
 *    of the SAME transaction id, phase committed and a durable readback
 *    of the effect; Rollback REQUIRES phase rolled-back, the revision
 *    contract and the original effect back. An early sync terminal,
 *    another terminal or a refusal FAILS the scenario — no vacuous
 *    passes;
 *  - if anything fails after the apply landed, the cleanup restores the
 *    parameter through the same Safe Apply path and rethrows.
 */
import { test, expect, type Page } from "@playwright/test";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const APPLY = process.env.DUCKOS_LIVE_APPLY === "1";
// The isolated, per-VM reversible parameter: eth2 MTU. The two guests
// get different values from their own env files.
const TEST_MTU = Number(process.env.DUCKOS_LIVE_TEST_MTU ?? 1400);
const REST_MTU = 1500; // the committed value on both stands

test.skip(
  !BASE || !APPLY || !LIVE_USER,
  "live apply gate needs DUCKOS_LIVE_URL, DUCKOS_LIVE_APPLY=1 and DUCKOS_LIVE_USER",
);

async function loginAndToken(page: Page): Promise<string> {
  await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
  const passwordField = page.locator('input[type="password"]').first();
  await passwordField.waitFor({ state: "visible", timeout: 20_000 });
  const usernameField = page
    .locator('input[name="username"], input[autocomplete="username"]')
    .first();
  if ((await usernameField.count()) > 0) {
    await usernameField.fill(LIVE_USER);
  }
  await passwordField.fill(LIVE_PASSWORD);
  await page.keyboard.press("Enter");
  // Wait for the SHELL to render (h1 visible, not the login heading) —
  // the login POST is asynchronous and the token lands in sessionStorage
  // only after the shell mounts; reading earlier races the submit.
  await page
    .locator("main h1")
    .filter({ hasNotText: "Welcome back" })
    .first()
    .waitFor({ state: "visible", timeout: 20_000 });
  await page
    .waitForLoadState("networkidle", { timeout: 20_000 })
    .catch(() => {});
  // The shell stores the session; reuse it for API calls from the page
  // context so the requests carry exactly what the UI carries.
  const token = await page.evaluate(async () => {
    const raw = window.sessionStorage.getItem("duckos.v1.session.v1");
    return raw ?? "";
  });
  expect(token, "session token must exist after login").not.toBe("");
  return token;
}

async function waitPending(
  request: import("@playwright/test").APIRequestContext,
  auth: Record<string, string>,
  rid: string,
  want: string,
  timeoutMs = 30_000,
): Promise<string> {
  const deadline = Date.now() + timeoutMs;
  let phase = "";
  while (Date.now() < deadline) {
    const st = await request.get(BASE + "/api/v1/config/status", {
      headers: auth,
    });
    const body = await st.json();
    const pending = body.pending ?? null;
    phase = pending?.phase ?? "none";
    if (!pending || pending.id !== rid) {
      // Resolved without us (refusal terminal / expiry): the durable
      // outcome row is the evidence.
      const outcomes = body.outcomes ?? [];
      const mine = outcomes.find(
        (o: { transactionId: string }) => o.transactionId === rid,
      );
      return mine ? `outcome:${mine.result}` : `gone:${phase}`;
    }
    if (pending.phase === want) return phase;
    await new Promise((r) => setTimeout(r, 250));
  }
  return `timeout:${phase}`;
}

type CurrentBody = {
  revision: string;
  configuration?: {
    interfaces?: Array<Record<string, unknown>>;
    routes?: unknown;
    firewall?: unknown;
    dns?: unknown;
  };
};

async function readCurrent(
  request: import("@playwright/test").APIRequestContext,
  auth: Record<string, string>,
): Promise<CurrentBody> {
  const st = await request.get(BASE + "/api/v1/config/current", {
    headers: auth,
  });
  expect(st.status()).toBe(200);
  return (await st.json()) as CurrentBody;
}

function eth2Mtu(body: CurrentBody): unknown {
  const iface = (body.configuration?.interfaces ?? []).find(
    (i) => i.id === "eth2",
  );
  return iface?.mtu;
}

/** Candidate = committed config verbatim EXCEPT the eth2 MTU. */
function candidate(body: CurrentBody, mtu: number) {
  const carried = body.configuration ?? ({} as CurrentBody["configuration"]);
  return {
    version: 1 as const,
    interfaces: (carried.interfaces ?? []).map(
      (iface: Record<string, unknown>) =>
        iface.id === "eth2" ? { ...iface, mtu } : iface,
    ),
    routes: carried.routes,
    firewall: carried.firewall,
    dns: carried.dns,
  };
}

async function applyCandidate(
  request: import("@playwright/test").APIRequestContext,
  auth: Record<string, string>,
  base: string,
  mtu: number,
  reason: string,
): Promise<string> {
  const rid = crypto.randomUUID().replaceAll("-", "");
  const apply = await request.post(BASE + "/api/v1/config/apply", {
    headers: { ...auth, "Content-Type": "application/json" },
    data: {
      requestId: rid,
      expected: base,
      candidate: candidate(await readCurrent(request, auth), mtu),
      actor: LIVE_USER || "owner",
      reason,
      windowSeconds: 120,
    },
  });
  expect([200, 202]).toContain(apply.status());
  const tx = await apply.json();
  console.log("[live] apply tx:", rid, "phase:", tx.phase);
  return rid;
}

/**
 * Best-effort restore of the eth2 MTU through the same Safe Apply path.
 * Used when a test fails after its apply landed: the stand must not
 * keep the test parameter.
 */
async function restoreMtu(
  request: import("@playwright/test").APIRequestContext,
  auth: Record<string, string>,
  want: number,
): Promise<boolean> {
  try {
    const cur = await readCurrent(request, auth);
    if (eth2Mtu(cur) === want) return true;
    const rid = await applyCandidate(
      request,
      auth,
      cur.revision,
      want,
      "live safe-apply cleanup restore",
    );
    const reached = await waitPending(
      request,
      auth,
      rid,
      "awaiting-confirmation",
    );
    if (reached !== "awaiting-confirmation") return false;
    const confirm = await request.post(`${BASE}/api/v1/config/confirm/${rid}`, {
      headers: auth,
    });
    return confirm.status() === 200;
  } catch (e) {
    console.log("[live] cleanup restore failed:", String(e).slice(0, 120));
    return false;
  }
}

test("live: apply → confirm → committed with a durable MTU effect", async ({
  page,
  request,
}) => {
  test.setTimeout(300_000);
  const token = await loginAndToken(page);
  const auth = { Authorization: `Bearer ${token}` };

  const cur = await readCurrent(request, auth);
  const base: string = cur.revision;
  const originalMtu = eth2Mtu(cur);
  expect(originalMtu, "committed eth2 must carry an MTU").toBe(REST_MTU);

  let rid = "";
  try {
    rid = await applyCandidate(
      request,
      auth,
      base,
      TEST_MTU,
      "live browser safe-apply chain (eth2 mtu)",
    );

    // STRICT: the chain must pass through the confirmation window. A
    // sync committed/rolled-back terminal is a DIFFERENT terminal — the
    // scenario fails instead of passing vacuously (live witness: the
    // old early-return accepted any terminal as PASS).
    const reached = await waitPending(
      request,
      auth,
      rid,
      "awaiting-confirmation",
    );
    console.log("[live] pending reached:", reached);
    expect(reached, "the transaction must reach awaiting-confirmation").toBe(
      "awaiting-confirmation",
    );

    // Confirm through the same id; log the full exchange for the
    // journal cross-check.
    const confirm = await request.post(`${BASE}/api/v1/config/confirm/${rid}`, {
      headers: auth,
    });
    console.log("[live] confirm status:", confirm.status(), "tx:", rid);
    console.log("[live] confirm body:", (await confirm.text()).slice(0, 220));
    expect(confirm.status()).toBe(200);
    const done = await confirm.json();
    expect(done.phase).toBe("committed");
    expect(done.receipt.newRevision).not.toBe(base);

    // DURABLE EFFECT: the committed config now carries the test MTU.
    const after = await readCurrent(request, auth);
    expect(eth2Mtu(after), "the committed config must carry the test MTU").toBe(
      TEST_MTU,
    );
    expect(after.revision).toBe(done.receipt.newRevision);

    // The UI reopen surface shows the journal state (production payload).
    await page.goto(BASE + "/#/system/changes", {
      waitUntil: "domcontentloaded",
    });
    await expect(page.locator("body")).toContainText(
      done.receipt.newRevision.slice(0, 12),
      { timeout: 15_000 },
    );
  } finally {
    // Own-object cleanup through the proper path: the MTU returns to
    // the committed value even when an assertion above failed.
    const restored = await restoreMtu(request, auth, REST_MTU);
    console.log("[live] cleanup restored MTU:", restored, "->", REST_MTU);
    expect(restored, "cleanup must restore the eth2 MTU").toBe(true);
  }
});

test("live: operator rollback returns the prior revision and the original effect", async ({
  page,
  request,
}) => {
  test.setTimeout(300_000);
  const token = await loginAndToken(page);
  const auth = { Authorization: `Bearer ${token}` };
  const cur = await readCurrent(request, auth);
  const base: string = cur.revision;
  const originalMtu = eth2Mtu(cur);
  expect(originalMtu, "committed eth2 must carry an MTU").toBe(REST_MTU);
  // A DIFFERENT reversible value from the confirm test, so the two
  // scenarios never alias each other's state.
  const rbMtu = TEST_MTU + 10;

  const rid = await applyCandidate(
    request,
    auth,
    base,
    rbMtu,
    "live operator rollback chain (eth2 mtu)",
  );

  // STRICT: same contract as the confirm test — the rollback chain must
  // reach awaiting-confirmation; another terminal fails the scenario.
  const reached = await waitPending(
    request,
    auth,
    rid,
    "awaiting-confirmation",
  );
  console.log("[live] rollback pending reached:", reached);
  expect(reached, "the transaction must reach awaiting-confirmation").toBe(
    "awaiting-confirmation",
  );

  const rb = await request.post(`${BASE}/api/v1/config/rollback/${rid}`, {
    headers: { ...auth, "Content-Type": "application/json" },
    data: { reason: "live rollback verification" },
  });
  expect(rb.status()).toBe(200);
  const out = await rb.json();
  // The revision contract: the rollback of THIS id returns the prior
  // revision and the rolled-back terminal.
  expect(out.phase).toBe("rolled-back");
  expect(out.receipt.newRevision).toBe(base);

  // The ORIGINAL EFFECT is back: the committed MTU is the pre-apply
  // value, not the test value.
  const after = await readCurrent(request, auth);
  expect(after.revision, "the revision must return to the base").toBe(base);
  expect(
    eth2Mtu(after),
    "the committed MTU must return to the original value",
  ).toBe(originalMtu);
});
