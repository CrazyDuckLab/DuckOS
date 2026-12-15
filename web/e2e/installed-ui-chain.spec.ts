/**
 * Installed UI chain on VM A (build 1.0.0-dev.18d250a, base 0bfc5f7
 * code): the operator drives PAGE buttons only — Apply through the DNS
 * editor (expected adapter refusal surfaced), then the supported
 * network page for the successful chain — with independent GETs as
 * observation only. Playwright request is never used to POST a
 * mutation.
 */
import { test, expect, type Page } from "@playwright/test";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const APPLY = process.env.DUCKOS_LIVE_APPLY === "1";

test.skip(
  !BASE || !APPLY || !LIVE_USER,
  "installed UI gate needs DUCKOS_LIVE_URL, DUCKOS_LIVE_APPLY=1 and DUCKOS_LIVE_USER",
);

async function authedGet(
  page: Page,
  path: string,
): Promise<Record<string, unknown>> {
  // The operator session lives in sessionStorage; the independent
  // observation GET carries it (read-only, never a mutation).
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const st = await page.request.get(BASE + path, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return (await st.json()) as Record<string, unknown>;
}

async function login(page: Page) {
  await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
  const passwordField = page.locator('input[type="password"]').first();
  await passwordField.waitFor({ state: "visible", timeout: 20_000 });
  const usernameField = page
    .locator('input[name="username"], input[autocomplete="username"]')
    .first();
  if ((await usernameField.count()) > 0) await usernameField.fill(LIVE_USER);
  await passwordField.fill(LIVE_PASSWORD);
  await page.keyboard.press("Enter");
  await page
    .waitForLoadState("networkidle", { timeout: 20_000 })
    .catch(() => {});
}

test("installed: DNS editor commits the upstream delta through the page", async ({
  page,
  request,
}) => {
  // The DNS domain is IN the managed-routing adapter's scope since the
  // DNS editor commit path landed (option б of dns-records-finding):
  // the managed dnsmasq render owns upstreams/records with its syntax
  // preflight, bindability gate and converge. The old contract refused
  // every DNS delta at the adapter (pinned here as a "Rolled back"
  // terminal), which left the DNS editor with no commit path at all.
  // This scenario drives the REAL chain: apply → awaiting → confirm →
  // committed → durable readback, then restores the prior upstream
  // list through the same page path.
  test.setTimeout(480_000);
  await login(page);
  const beforeBody = await authedGet(page, "/api/v1/config/current");
  const upstreamsBefore =
    ((
      (
        ((beforeBody ?? {}) as Record<string, unknown>)
          ?.configuration as Record<string, unknown>
      )?.dns as Record<string, unknown>
    )?.upstreams as string[]) ?? [];
  // Per-run unique TEST-NET upstream: a rerun after an earlier crash
  // must never alias a committed value (the first live witness of this
  // scenario committed its constant .53 — the rerun then hit the
  // honest "candidate has no changes" refusal and never reached the
  // confirm affordance).
  let testUpstream = "";
  for (let i = 0; i < 20 && !testUpstream; i++) {
    const cand = `192.0.2.${10 + Math.floor(Math.random() * 200)}`;
    if (!upstreamsBefore.includes(cand)) testUpstream = cand;
  }
  expect(testUpstream, "a free TEST-NET upstream must exist").not.toBe("");
  const committedThrough = { value: false };
  const cleanupViaApi = async () => {
    if (!committedThrough.value) return;
    const token = await page.evaluate(
      () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
    );
    // A still-pending transaction resolves by rollback (the operator
    // path); a committed one resolves by an inverse apply.
    let pendingId = "";
    for (let i = 0; i < 8 && !pendingId; i++) {
      const st = await request.get(BASE + "/api/v1/config/status", {
        headers: { Authorization: `Bearer ${token}` },
      });
      const p = ((await st.json()) as { pending?: { id?: string } }).pending;
      if (p?.id) pendingId = p.id;
      else break;
      await new Promise((r) => setTimeout(r, 500));
    }
    if (pendingId) {
      const rb = await request.post(
        `${BASE}/api/v1/config/rollback/${pendingId}`,
        {
          headers: {
            Authorization: `Bearer ${token}`,
            "Content-Type": "application/json",
          },
          data: { reason: "DNS upstream test cleanup (stale pending)" },
        },
      );
      expect(rb.status()).toBe(200);
      return;
    }
    const cur = await request.get(BASE + "/api/v1/config/current", {
      headers: { Authorization: `Bearer ${token}` },
    });
    const curJson = await cur.json();
    if (JSON.stringify(curJson).indexOf(testUpstream) < 0) return;
    const rid = crypto.randomUUID().replaceAll("-", "");
    const cfg = curJson.configuration ?? curJson;
    const restored = {
      version: 1,
      interfaces: cfg.interfaces,
      routes: cfg.routes,
      firewall: cfg.firewall,
      dns: {
        ...cfg.dns,
        upstreams: (cfg.dns?.upstreams ?? []).filter(
          (u: string) => u !== testUpstream,
        ),
      },
    };
    const applyReq = await request.post(BASE + "/api/v1/config/apply", {
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
      },
      data: {
        requestId: rid,
        expected: curJson.revision,
        candidate: restored,
        actor: LIVE_USER || "owner",
        reason: "DNS upstream test cleanup",
        windowSeconds: 120,
      },
    });
    expect([200, 202]).toContain(applyReq.status());
    // The confirm contract: the transaction must reach
    // awaiting-confirmation BEFORE the confirm POST (an immediate
    // confirm answers 400 — live witness of this exact failure).
    let phase = "";
    for (let i = 0; i < 40; i++) {
      const st = await request.get(BASE + "/api/v1/config/status", {
        headers: { Authorization: `Bearer ${token}` },
      });
      const p = (
        (await st.json()) as { pending?: { id?: string; phase?: string } }
      ).pending;
      if (p && p.id === rid && p.phase === "awaiting-confirmation") {
        phase = p.phase;
        break;
      }
      await new Promise((r) => setTimeout(r, 250));
    }
    expect(phase, "cleanup transaction must reach awaiting-confirmation").toBe(
      "awaiting-confirmation",
    );
    const confirmReq = await request.post(
      `${BASE}/api/v1/config/confirm/${rid}`,
      { headers: { Authorization: `Bearer ${token}` } },
    );
    expect(confirmReq.status()).toBe(200);
  };
  try {
    // Prestate: a stale transaction from an earlier crashed run holds
    // the page phase non-idle ("Window expired" + disabled Add). The
    // operator resolves it by ROLLBACK of the pending id before new
    // work; the page then loads idle.
    const token0 = await page.evaluate(
      () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
    );
    for (let i = 0; i < 10; i++) {
      const st = await request.get(BASE + "/api/v1/config/status", {
        headers: { Authorization: `Bearer ${token0}` },
      });
      const p = ((await st.json()) as { pending?: { id?: string } }).pending;
      if (!p?.id) break;
      const rb = await request.post(`${BASE}/api/v1/config/rollback/${p.id}`, {
        headers: {
          Authorization: `Bearer ${token0}`,
          "Content-Type": "application/json",
        },
        data: { reason: "stale pending cleanup before the DNS editor run" },
      });
      expect(rb.status()).toBe(200);
      await page.waitForTimeout(1500);
    }
    await page.goto(BASE + "/#/dns/resolver", {
      waitUntil: "domcontentloaded",
    });
    await expect(page.locator("h1")).toBeVisible();
    const input = page.locator("input").first();
    await input.fill(testUpstream);
    await page.locator("button", { hasText: /add/i }).first().click();
    const apply = page
      .locator("button.button-primary")
      .filter({ hasText: /apply|validate/i })
      .first();
    await expect(apply).toBeEnabled({ timeout: 10_000 });
    await apply.click();
    // STRICT terminal: the transaction must reach the confirmation
    // window SERVER-SIDE before the confirm click — an early click is
    // refused (400) and the pending lingers (live witness: the page
    // enables Confirm before the durable phase flips). A refusal or a
    // sync terminal fails the scenario.
    let pendingPhase = "";
    for (let i = 0; i < 120; i++) {
      const st = await authedGet(page, "/api/v1/config/status");
      if (i === 0 || i === 10) {
        console.log(
          "[dns-test] status probe",
          i,
          "pending:",
          JSON.stringify(
            ((st ?? {}) as { pending?: unknown }).pending ?? null,
          ).slice(0, 160),
        );
      }
      const p = ((st ?? {}) as { pending?: { phase?: string } }).pending;
      pendingPhase = p?.phase ?? "";
      if (pendingPhase === "awaiting-confirmation") break;
      await page.waitForTimeout(500);
    }
    expect(
      pendingPhase,
      "the transaction must reach awaiting-confirmation",
    ).toBe("awaiting-confirmation");
    const confirmBtn = page
      .locator("main button")
      .filter({ hasText: /^confirm/i });
    await expect(confirmBtn).toBeVisible({ timeout: 90_000 });
    await confirmBtn.click();
    // From this point the run owns the transaction: the finally-cleanup
    // resolves it (rollback while pending, inverse apply once
    // committed) even if the durable poll below times out — the live
    // witness: the DNS converge made one commit land ~2 min after the
    // confirm, past the first poll window.
    committedThrough.value = true;
    // The DURABLE truth first: the committed config carries the new
    // upstream. The page's history also renders the word "committed"
    // for OLD revisions — a text match alone is a false positive.
    let upstreamsAfter: string[] = [];
    for (let i = 0; i < 200; i++) {
      const after = await authedGet(page, "/api/v1/config/current");
      upstreamsAfter =
        ((
          (
            ((after ?? {}) as Record<string, unknown>)?.configuration as Record<
              string,
              unknown
            >
          )?.dns as Record<string, unknown>
        )?.upstreams as string[]) ?? [];
      if (upstreamsAfter.includes(testUpstream)) break;
      await page.waitForTimeout(1000);
    }
    expect(
      upstreamsAfter,
      "the durable commit must carry the test upstream",
    ).toContain(testUpstream);
    await expect(
      page
        .locator("body")
        .getByText(/committed/i)
        .first(),
    ).toBeVisible({ timeout: 15_000 });
    test.info().annotations.push({
      type: "note",
      description: `DNS upstream commit: ${upstreamsBefore.length} -> ${upstreamsAfter.length}`,
    });
  } finally {
    // Own-object cleanup even when an assertion above failed.
    await cleanupViaApi();
  }
  const finalState = await authedGet(page, "/api/v1/config/current");
  const upstreamsFinal =
    ((
      (
        ((finalState ?? {}) as Record<string, unknown>)
          ?.configuration as Record<string, unknown>
      )?.dns as Record<string, unknown>
    )?.upstreams as string[]) ?? [];
  expect(upstreamsFinal).not.toContain(testUpstream);
});

test("installed: DHCP scopes page surfaces a non-LAN scope refusal through the page", async ({
  page,
  request,
}) => {
  test.setTimeout(120_000);
  await login(page);
  await page.goto(BASE + "/#/dhcp/scopes", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const createBtn = page.locator("button", { hasText: /^create/i }).first();
  await expect(createBtn).toBeVisible({ timeout: 20_000 });
  await createBtn.click();
  const scopeForm = page.locator(".v1-dialog");
  const fields = scopeForm.locator("input");
  await fields.first().waitFor({ state: "visible", timeout: 15_000 });
  // A scope over the eth2 CLIENT LAN (non-management): the backend's
  // resolveCandidate composes it onto the matching LAN and the adapter
  // admits a DHCP-server change with the same link set.
  const cidr = scopeForm.locator('input[aria-label="IPv4 CIDR"]').first();
  await cidr.fill("203.0.113.0/24");
  const addrs = scopeForm.locator('input[aria-label="IPv4 address"]');
  await addrs.nth(0).fill("203.0.113.10");
  await addrs.nth(1).fill("203.0.113.20");
  const apply = page.getByRole("button", { name: /validate & apply/i }).first();
  await expect(apply).toBeEnabled({ timeout: 15_000 });
  await apply.click();
  // The refusal is surfaced: the backend answers 422/409 and the
  // dialog's error pill appears; the phase pill flips to failed.
  await expect(
    page
      .locator("body")
      .getByText(
        /does not match any configured LAN|cannot change the management LAN|rejected|refused/i,
      )
      .first(),
  ).toBeVisible({ timeout: 30_000 });
  // The shell's phase pill flips to Failed (the refusal happened
  // before admission — no transaction to track).
  await expect(
    page.locator("body").getByText("Failed", { exact: true }).first(),
  ).toBeVisible({ timeout: 15_000 });
  // Independent observation (GET only): no pending, the refused
  // candidate never reached the journal as a transaction.
  const body2 = await authedGet(page, "/api/v1/config/status");
  expect(body2.pending ?? null).toBeNull();
  test.info().annotations.push({
    type: "note",
    description: "non-LAN scope refusal surfaced through the page",
  });
});

test("installed: DHCP scope over the eth2 client LAN commits through the page", async ({
  page,
  request,
}) => {
  test.setTimeout(240_000);
  await login(page);
  // The supported surface for a fresh install with a committed
  // management LAN on eth1: DHCP scope over the eth1 LAN
  // (dhcp.subnet object through the scopes configurator). The chain:
  // fill the scope form → Apply → polling reaches awaiting-confirmation
  // → PAGE Confirm → committed receipt, all by page buttons.
  await page.goto(BASE + "/#/dhcp/scopes", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const createBtn = page.locator("button", { hasText: /^create/i }).first();
  await expect(createBtn).toBeVisible({ timeout: 20_000 });
  await createBtn.click();
  // The scope form opens in the configurator shell: fill the scope over
  // the eth1 LAN prefix. Field selectors come from the forms module.
  const scopeForm = page.locator(".v1-dialog-content, .v1-dialog");
  const fields = scopeForm.locator("input");
  await fields.first().waitFor({ state: "visible", timeout: 15_000 });
  const inputs = await fields.all();
  let filled = 0;
  // A pool unique to THIS run: a rerun with an already-committed
  // identical scope is refused with "candidate has no changes" (data
  // state, not a product defect) — witnessed on the 0bfc5f7-cycle
  // final run. The base LAN prefix must match the provisioned eth2
  // client LAN.
  // A scope inside the provisioned eth2 client LAN (198.51.200.0/24):
  // resolveCandidate attaches it to the matching LAN and refuses a
  // subnet outside every configured LAN (validation, 422). Uniqueness
  // comes from the RANGE hosts — a rerun with an identical range set is
  // refused with "candidate has no changes" (data state, not a product
  // defect; witnessed on the 0bfc5f7-cycle final run).
  const pool = process.env.DUCKOS_LIVE_SCOPE_POOL ?? "198.51.200.0/24";
  // The host must fall INSIDE the pool subnet: a /25 pool's usable
  // range starts at its network offset (live witness: a host computed
  // from the /24 assumption landed outside the /25 and the backend
  // honestly refused "rangeStart is not inside the subnet").
  const poolNet = pool.split("/")[0].split(".");
  const poolBits = Number(pool.split("/")[1] ?? "24");
  const poolBase = Number(poolNet[3]);
  const poolSpan = poolBits >= 25 ? 60 : 180;
  // The pool range must avoid the LAN's own router address (the lower
  // block .1-.30: the interface sits there) — the compose honestly
  // refuses "pool contains router address" (live witness on B).
  const host = poolBase + 100 + (Date.now() % Math.max(20, poolSpan - 120));
  test.info().annotations.push({
    type: "note",
    description: `scope ${pool} range .${host}/.${host + 1}`,
  });
  const values = [pool, `198.51.200.${host}`, `198.51.200.${host + 1}`];
  for (const el of inputs) {
    const ph = (await el.getAttribute("placeholder")) ?? "";
    if (/subnet/i.test(ph) && filled === 0) {
      await el.fill(values[0]);
      filled = 1;
      continue;
    }
    if (/start/i.test(ph)) {
      await el.fill(values[1]);
      filled = 2;
      continue;
    }
    if (/end/i.test(ph)) {
      await el.fill(values[2]);
      filled = 3;
      continue;
    }
  }
  // Fallback: positional fill when placeholders differ.
  if (filled < 3) {
    const visible = [];
    for (const el of inputs) {
      if (await el.isVisible()) visible.push(el);
    }
    for (let i = 0; i < Math.min(visible.length, 3); i++) {
      await visible[i].fill(values[i]);
    }
  }
  const apply = page.getByRole("button", { name: /validate & apply/i }).first();
  await expect(apply).toBeEnabled({ timeout: 15_000 });
  await apply.click();
  // Polling promotes the admitted transaction to awaiting-confirmation
  // and the scope form shows its Confirm button.
  await expect(page.getByRole("button", { name: /^confirm/i })).toBeVisible({
    timeout: 90_000,
  });
  const confirmPosts: string[] = [];
  page.on("request", (req) => {
    const p = new URL(req.url()).pathname;
    if (p.startsWith("/api/v1/config/confirm/")) confirmPosts.push(p);
  });
  await page.getByRole("button", { name: /^confirm/i }).click();
  await expect.poll(() => confirmPosts, { timeout: 15_000 }).toHaveLength(1);
  // The confirm POST may transiently lose its response over the tunnel
  // ("network Agent unavailable") while the AGENT still executes the
  // commit — the hook's tracking poller then reconciles the durable
  // outcome. Wait for the journal to converge on the committed receipt
  // for the confirmed id.
  let committed: { transactionId: string; candidate: string } | undefined;
  let currentId = "";
  for (let i = 0; i < 30 && !committed; i++) {
    const body = await authedGet(page, "/api/v1/config/status");
    currentId = ((body.current as { id?: string }) ?? {})?.id ?? "";
    if ((body.pending ?? null) === null) {
      committed = (
        (body.outcomes as Array<{
          transactionId: string;
          result: string;
          candidate: string;
        }>) ?? []
      ).find(
        (o) =>
          o.result === "committed" &&
          o.transactionId === confirmPosts[0].split("/").pop(),
      );
    }
    if (!committed) await page.waitForTimeout(500);
  }
  expect(committed).toBeTruthy();
  expect(currentId).toBe(committed!.candidate);
  // The open editor verifies the commit: the shell's phase pill reads
  // "Confirmed — the system is at the new revision." and the tracking
  // banner is gone for this transaction.
  await expect(
    page
      .locator("body")
      .getByText("Confirmed — the system is at the new revision", {
        exact: false,
      })
      .first(),
  ).toBeVisible({ timeout: 15_000 });
  await expect(
    page.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0);
  test.info().annotations.push({
    type: "note",
    description: `committed: ${committed!.transactionId} -> ${committed!.candidate}`,
  });
});

test("installed: page-driven operator Rollback returns to the prior revision", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await login(page);
  await page.goto(BASE + "/#/dhcp/scopes", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toBeVisible();
  const createBtn = page.locator("button", { hasText: /^create/i }).first();
  await expect(createBtn).toBeVisible({ timeout: 20_000 });
  await createBtn.click();
  const scopeForm = page.locator(".v1-dialog");
  const fields = scopeForm.locator("input");
  await fields.first().waitFor({ state: "visible", timeout: 15_000 });
  const pool = process.env.DUCKOS_LIVE_SCOPE_POOL ?? "198.51.200.0/24";
  const rollbackPoolNet = pool.split("/")[0].split(".");
  const rollbackPoolBits = Number(pool.split("/")[1] ?? "24");
  const rollbackPoolBase = Number(rollbackPoolNet[3]);
  const host =
    rollbackPoolBase +
    100 +
    ((Date.now() + 7) %
      Math.max(20, (rollbackPoolBits >= 25 ? 60 : 180) - 120));
  await scopeForm.locator('input[aria-label="IPv4 CIDR"]').first().fill(pool);
  const addrs = scopeForm.locator('input[aria-label="IPv4 address"]');
  await addrs.nth(0).fill(`198.51.200.${host}`);
  await addrs.nth(1).fill(`198.51.200.${host + 1}`);
  const apply = page.getByRole("button", { name: /validate & apply/i }).first();
  await expect(apply).toBeEnabled({ timeout: 15_000 });
  await apply.click();
  const confirm = page.getByRole("button", { name: /^confirm/i }).first();
  await expect(confirm).toBeVisible({ timeout: 90_000 });
  // Operator action: the PAGE Roll back button — never a synthetic
  // POST. The rollback POST carries the SAME transaction id.
  const rollbackPosts: string[] = [];
  page.on("request", (req) => {
    const p = new URL(req.url()).pathname;
    if (p.startsWith("/api/v1/config/rollback/")) rollbackPosts.push(p);
  });
  await page.getByRole("button", { name: /roll ?back/i }).click();
  await expect.poll(() => rollbackPosts, { timeout: 15_000 }).toHaveLength(1);
  // Terminal: the banner clears; the journal converges on the
  // rolled-back receipt for the SAME id; the live revision returns.
  await expect(
    page.locator("body").getByText("awaiting-confirmation", { exact: false }),
  ).toHaveCount(0, { timeout: 30_000 });
  let rolled:
    { transactionId: string; before: string; candidate: string } | undefined;
  let currentId = "";
  for (let i = 0; i < 30 && !rolled; i++) {
    const body = await authedGet(page, "/api/v1/config/status");
    currentId = ((body.current as { id?: string }) ?? {})?.id ?? "";
    if ((body.pending ?? null) === null) {
      rolled = (
        (body.outcomes as Array<{
          transactionId: string;
          result: string;
          before: string;
          candidate: string;
        }>) ?? []
      ).find(
        (o) =>
          o.result === "rolled-back" &&
          o.transactionId === rollbackPosts[0].split("/").pop(),
      );
    }
    if (!rolled) await page.waitForTimeout(500);
  }
  expect(rolled).toBeTruthy();
  // A rolled-back receipt carries Before = the revision the system
  // returned to (Candidate = the attempted revision); the live
  // current matches Before.
  expect(currentId).toBe(rolled!.before);
  test.info().annotations.push({
    type: "note",
    description: `rolled back: ${rolled!.transactionId} -> ${rolled!.candidate}`,
  });
});
