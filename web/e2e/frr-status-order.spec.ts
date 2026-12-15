import { test, expect, type Page, type Route } from "@playwright/test";

/**
 * Delayed FRR status response in the REAL bundle (chromium): the real
 * useFrrTransaction and the real ConfiguratorShell, scripted
 * GET /api/v1/frr answers (outputs/codex-handoff-8ddb19c-reaccept
 * REPORT P2). The bounded poll and a manual/after-apply read overlap,
 * and the network does not preserve their order. Here the responses
 * that observed pending A are HELD; the journal moves on to pending
 * B; the reads that observe B land first; then the held A responses
 * arrive last. The page must keep the newer pending B and its actions
 * (Confirm posts B — never the already-replaced A).
 *
 * Browser evidence against synthetic fixtures only: it pins the UI
 * ordering contract, not the installed journal (the installed witness
 * is live-frr-tx.spec.ts "a delayed status response cannot displace
 * the newer pending").
 */

const SESSION_KEY = "duckos.v1.session.v1";
const OLDER = "AOLDERPENDING0001";
const NEWER = "BNEWERPENDING0002";
const PREFIX = (id: string) => `FRR transaction ${id.slice(0, 12)}`;

type Held = { route: Route; body: Record<string, unknown> };

// The editor must read the authoritative FRR config before it can submit.
// Reloading during that read is different from reopening an accepted Apply.
test("reload during the FRR pre-submit read leaves no pending transaction", async ({
  page,
}) => {
  const writes: string[] = [];
  let hold = false;
  const waiting: Route[] = [];
  await page.addInitScript(
    (key) => sessionStorage.setItem(key, "fixture"),
    SESSION_KEY,
  );
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path.startsWith("/api/v1/frr") && request.method() !== "GET") {
      writes.push(path);
      return route.fulfill({ status: 409 });
    }
    if (path === "/api/v1/frr") {
      if (hold) {
        waiting.push(route);
        return;
      }
      return route.fulfill({ json: statusDoc(null) });
    }
    if (path === "/api/v1/auth/status") return route.fulfill({ status: 404 });
    if (path === "/api/v1/health")
      return route.fulfill({ json: { status: "ok", schemaVersion: "1" } });
    if (path.startsWith("/api/v1/objects/"))
      return route.fulfill({
        json: { snapshotId: "fixture", complete: true, items: [] },
      });
    return route.fulfill({
      status: 503,
      json: { message: "Unavailable in fixture" },
    });
  });
  const editor = async () => {
    await page
      .locator("main button")
      .filter({ hasText: /^create/i })
      .first()
      .click();
    await expect(page.getByLabel("Map name")).toBeVisible();
  };
  await page.goto("/#/routing/filters");
  await editor();
  await page.getByLabel("Map name").fill("rm-reload");
  await page.getByLabel("Map action").selectOption("permit");
  await page.getByLabel("Match prefix list").fill("pl-reload");
  await page.getByLabel("Set clause").fill("metric 110");
  hold = true;
  await page
    .getByRole("button", { name: /validate & apply/i })
    .first()
    .click();
  await expect.poll(() => waiting.length).toBeGreaterThan(0);
  expect(writes).toEqual([]);
  await page.reload({ waitUntil: "domcontentloaded" });
  hold = false;
  for (const route of waiting) await route.abort().catch(() => {});
  const read = page.waitForResponse(
    (r) => r.url().endsWith("/api/v1/frr") && r.ok(),
  );
  await editor();
  await read;
  await expect(page.getByTestId("frr-confirm")).toHaveCount(0);
  await expect(page.getByTestId("frr-rollback")).toHaveCount(0);
  expect(writes).toEqual([]);
});

function statusDoc(pendingID: string | null, outcomes: unknown[] = []) {
  return {
    status: {},
    config: { daemons: ["zebra", "bgpd"], bgp: [], routeMaps: [] },
    transaction: {
      wired: true,
      pending: pendingID !== null,
      pendingID,
      pendingPhase: pendingID !== null ? "awaiting-confirmation" : "",
      deadline:
        pendingID !== null ? new Date(Date.now() + 300_000).toISOString() : "",
      currentID: "fixture-current",
      history: 1,
      outcomes,
    },
  };
}

test("a delayed status response cannot displace the newer pending or its actions", async ({
  page,
}) => {
  test.setTimeout(120_000);
  let journal: string | null = OLDER;
  let outcomes: unknown[] = [];
  // Once the page shows A, every read observing the OLDER pending is
  // held in flight. The editor carries two hook instances — the
  // page's and the shell's fallback — and both poll; the journal
  // moves on only after EACH holds a snapshot of A, so the rendered
  // instance is guaranteed to receive a delayed stale response.
  let armed = false;
  // Once B is on the page no further read may land: without this the
  // bounded poll re-reads B within 5 s and a retrying assertion would
  // never see the stale flip (first draft of this spec was green on
  // the unfixed hook for exactly that reason).
  let frozen = false;
  const held: Held[] = [];
  const confirmPosts: unknown[] = [];

  await page.addInitScript(
    ([key]) => {
      sessionStorage.setItem(key, "synthetic-browser-fixture");
    },
    [SESSION_KEY],
  );
  await page.route("**/api/v1/**", async (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === "/api/v1/auth/status") return route.fulfill({ status: 404 });
    if (path === "/api/v1/health")
      return route.fulfill({ json: { status: "ok", schemaVersion: "1" } });
    if (path.startsWith("/api/v1/objects/"))
      return route.fulfill({
        json: { snapshotId: "fixture-snapshot", complete: true, items: [] },
      });
    if (path === "/api/v1/frr" && req.method() === "GET") {
      const snapshot = statusDoc(journal, outcomes);
      if (frozen) return;
      if (armed && journal === OLDER) {
        held.push({ route, body: snapshot });
        return;
      }
      return route.fulfill({ json: snapshot });
    }
    if (path === "/api/v1/frr/confirm" && req.method() === "POST") {
      confirmPosts.push(req.postDataJSON());
      journal = null;
      outcomes = [
        { id: NEWER, result: "committed" },
        { id: OLDER, result: "rolled-back" },
      ];
      return route.fulfill({ json: { result: "confirmed" } });
    }
    return route.fulfill({
      status: 503,
      json: { message: "API intentionally unavailable in browser fixture" },
    });
  });

  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));

  await page.goto("/#/routing/filters");
  await expect(page.locator("h1")).toBeVisible({ timeout: 30_000 });
  await page
    .locator("main button")
    .filter({ hasText: /^create/i })
    .first()
    .click();
  await page.locator('main input[aria-label="Map name"]').waitFor({
    state: "visible",
    timeout: 15_000,
  });
  // The reopen surface adopts the durable pending A with the SERVER id.
  await expect(page.locator("main")).toContainText(PREFIX(OLDER));

  // The next poll reads observe A and are held in flight — one per
  // hook instance.
  armed = true;
  await expect
    .poll(() => held.length, { timeout: 20_000 })
    .toBeGreaterThanOrEqual(2);
  // Another session replaced the pending: the journal now holds B and
  // the following reads land B first.
  journal = NEWER;
  await expect(page.locator("main")).toContainText(PREFIX(NEWER), {
    timeout: 20_000,
  });
  frozen = true;

  // The delayed responses (snapshots of A) arrive LAST. The page must
  // receive each of them before the DOM is read — and the read is a
  // plain snapshot: a retrying locator assertion could wait out the
  // stale flip until the next poll heals it.
  for (const h of held) {
    const delivered = page.waitForResponse(
      (r) => r.url().endsWith("/api/v1/frr") && r.request().method() === "GET",
    );
    await h.route.fulfill({ json: h.body });
    await delivered;
  }
  await page.waitForTimeout(500);
  const banner = await page.locator("main").innerText();
  // The newer pending and its actions survive: the banner still names
  // B, the older id is gone.
  expect(banner).toContain(PREFIX(NEWER));
  expect(banner).not.toContain(PREFIX(OLDER));
  const confirm = page.locator('[data-testid="frr-confirm"]');
  await expect(confirm).toBeEnabled();
  await confirm.click();
  await expect(page.locator("main")).toContainText(
    /Confirmed — FRR is at the new configuration/i,
  );
  expect(confirmPosts).toEqual([{ id: NEWER }]);
  expect(errors).toEqual([]);
});
