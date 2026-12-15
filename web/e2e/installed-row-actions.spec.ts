/**
 * Installed row actions on the live backend: the operator drives the
 * PAGE buttons only; the independent GET/SSH readbacks are observation.
 * Route → prestate → action → expected → observed → evidence per step;
 * the results land in UI-COVERAGE.jsonl through the run log.
 */
import { test, expect, type Page } from "@playwright/test";
import {
  identityClash,
  newRunIdentity,
} from "../src/configurators/peerTestIdentity";

const BASE = process.env.DUCKOS_LIVE_URL ?? "";
const LIVE_USER = process.env.DUCKOS_LIVE_USER ?? "";
const LIVE_PASSWORD = process.env.DUCKOS_LIVE_PASSWORD ?? "";
const SERVER_ID = process.env.DUCKOS_WG_SERVER_ID ?? "";

test.skip(
  !BASE || !SERVER_ID || !LIVE_USER,
  "row-actions gate needs DUCKOS_LIVE_URL, DUCKOS_WG_SERVER_ID and DUCKOS_LIVE_USER",
);

async function authedGet(
  page: Page,
  path: string,
): Promise<{ status: number; body: unknown }> {
  const token = await page.evaluate(
    () => window.sessionStorage.getItem("duckos.v1.session.v1") ?? "",
  );
  const st = await page.request.get(BASE + path, {
    headers: { Authorization: `Bearer ${token}` },
  });
  return { status: st.status(), body: await st.json() };
}

async function login(page: Page) {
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
    .waitForLoadState("networkidle", { timeout: 20_000 })
    .catch(() => {});
}

async function peerList(page: Page): Promise<Array<Record<string, unknown>>> {
  const r = await authedGet(
    page,
    `/api/v1/wireguard/peers?server=${SERVER_ID}`,
  );
  const body = r.body as Array<Record<string, unknown>>;
  return Array.isArray(body) ? body : [];
}

// Per-run test identity lives in src/configurators/peerTestIdentity —
// the ONE source of truth shared with the local regression. A fresh
// X25519 keypair every run, lab-safe allowedIPs, TEST-NET-1 endpoint
// metadata. The old fixture key equaled a live host's public key and
// the key-based pre-clean deleted the REAL neighbor (live witness: B's
// working peer removed 2026-11-27 23:12, BGP down on both stands from
// the same minute) — no fixture key and no key-based pre-clean exist
// anymore: a run deletes only the record IT created, by ID.

// Page-driven delete of one peer row: open the row's dialog, wait for
// the backdrop (the confirm click raced the dialog open and hit the row
// button again — live witness), confirm, and wait for the dialog to
// close before returning so the next step never fights the backdrop.
async function pageDeletePeer(page: Page, id: string): Promise<void> {
  await page
    .locator(`[data-object-id="${id}"] button:has-text("Delete")`)
    .click();
  const backdrop = page.locator("main .v1-dialog-backdrop");
  await backdrop.waitFor({ state: "visible", timeout: 8000 });
  const delBtn = page.locator("main button", { hasText: "Delete" }).last();
  if (await delBtn.count()) {
    await delBtn.click();
  } else {
    await page
      .locator("main button", { hasText: "Validate & apply" })
      .last()
      .click();
  }
  await backdrop.waitFor({ state: "detached", timeout: 15000 }).catch(() => {});
  await page.waitForTimeout(800);
}

test("installed: WireGuard peer create → edit → delete through page buttons", async ({
  page,
}) => {
  test.setTimeout(240_000);
  await login(page);

  const before = await peerList(page);
  const beforeNames = before.map((p) => String(p.name));
  // Unique per-run names so row scoping cannot collide with orphans.
  const runTag = "ui-action-" + Date.now().toString(36);
  // Per-run identity: nothing this run touches is reused or predictable.
  const ident = newRunIdentity();

  // Collision stop BEFORE any change: if the generated identity (or the
  // run tag) matches an existing record, the scenario stops here with a
  // clear result — a working neighbor is never a test input again.
  const clash = identityClash(before, ident, runTag);
  test.skip(
    clash !== undefined,
    "generated test identity collides with an existing peer — stopped before any change",
  );
  if (clash) return; // belt-and-braces for reporters that continue

  // CREATE through the page dialog.
  await page.goto(BASE + "/#/tunnels/wireguard/peers", {
    waitUntil: "domcontentloaded",
  });
  await page.locator("main button", { hasText: "Create" }).first().click();
  await page.locator('main input[aria-label="Server id"]').waitFor();
  await page.locator('main input[aria-label="Server id"]').fill(SERVER_ID);
  await page.locator('main input[aria-label="Peer name"]').fill(runTag);
  await page.locator('main input[aria-label="Public key"]').fill(ident.key);
  await page.locator('main textarea[aria-label="AllowedIPs"]').fill(ident.ips);
  await page.locator('main input[aria-label="Endpoint"]').fill(ident.endpoint);
  page.on("console", (m) => {
    if (m.type() === "error" || m.text().includes("direct")) {
      console.log("[console]", m.type(), m.text().slice(0, 200));
    }
  });
  page.on("response", (r) => {
    if (r.url().includes("/auth/login")) {
      console.log("[auth]", r.status(), r.url().slice(-40));
    }
  });
  page.on("request", (r) => {
    if (
      r.method() === "PUT" ||
      r.method() === "POST" ||
      r.method() === "DELETE"
    ) {
      console.log(
        "[wire]",
        r.method(),
        r.url().slice(-60),
        (r.postData() ?? "").slice(0, 160),
      );
    }
  });
  await page.locator("main button", { hasText: "Validate & apply" }).click();
  // The dialog must close on a successful direct apply; if it stays
  // open the page keeps the operator's error verbatim.
  await page
    .locator('main input[aria-label="Peer name"]')
    .waitFor({ state: "detached", timeout: 8000 })
    .catch(() => {});
  await page.waitForTimeout(1500);
  const toast = await page
    .locator("main [role=alert], main .v4-toast, main .toast")
    .allTextContents()
    .catch(() => []);
  console.log(
    "[row-actions] after create click, page text tail:",
    JSON.stringify((await page.locator("main").textContent())?.slice(-400)),
  );
  console.log("[row-actions] alerts:", JSON.stringify(toast).slice(0, 400));
  const afterCreate = await peerList(page);
  console.log(
    "[row-actions] afterCreate len:",
    afterCreate.length,
    "names:",
    JSON.stringify(afterCreate.map((p) => p.name)),
  );
  const created = afterCreate.find((p) => String(p.name).includes(runTag));
  expect(
    created,
    "the created peer must appear in the server's peer list",
  ).toBeTruthy();

  // EDIT: the row's action span carries the record id — data-object-id
  // (Objects.tsx stamps it) targets exactly the created peer's row. The
  // earlier ancestor-div xpath resolved to a container spanning the whole
  // table (rows are <table> markup: no div between td and the table
  // wrapper) and .last() clicked the LAST row's Edit — a b-peer row, not
  // the created peer (live witness: the F-16 A-side refusal).
  const createdId = String((created as { id: string }).id);
  const createdKey = String((created as { publicKey: string }).publicKey);
  await page
    .locator(`[data-object-id="${createdId}"] button:has-text("Edit")`)
    .click();
  await page.locator('main input[aria-label="Peer name"]').waitFor();
  // Prefill witness (the F-16 UI fix): the dialog must seed the form
  // from the stored record — an empty prefill would silently reset
  // allowedIPs/endpoint/keepalive to create-time defaults on save.
  const preKey = await page
    .locator('main input[aria-label="Public key"]')
    .inputValue();
  expect(preKey, "the edit dialog must preload the stored public key").toBe(
    createdKey,
  );
  const preIPs = await page
    .locator('main textarea[aria-label="AllowedIPs"]')
    .inputValue();
  expect(
    preIPs,
    "the edit dialog must preload the stored allowedIPs",
  ).toContain(ident.ips);
  const preEndpoint = await page
    .locator('main input[aria-label="Endpoint"]')
    .inputValue();
  expect(preEndpoint, "the edit dialog must preload the stored endpoint").toBe(
    ident.endpoint,
  );
  // The rename is the only field the operator touches; everything else
  // arrives from the record and must survive the save.
  await page
    .locator('main input[aria-label="Peer name"]')
    .fill(runTag + "-renamed");
  await page
    .locator("main button", { hasText: "Validate & apply" })
    .last()
    .click();
  await page.waitForTimeout(2500);
  // Capture the dialog's own verdict: a refusal surfaces verbatim.
  const editDialogText = await page
    .locator("main .v1-dialog, main .v1-dialog-content, main")
    .first()
    .textContent()
    .catch(() => "");
  const failedIdx = editDialogText?.indexOf("Failed");
  if (failedIdx !== undefined && failedIdx >= 0) {
    console.log(
      "[row-actions] edit dialog verdict:",
      JSON.stringify(editDialogText?.slice(failedIdx, failedIdx + 200)),
    );
  }
  // The list refresh races the dialog close — poll for the rename.
  let renamed: Record<string, unknown> | undefined;
  for (let i = 0; i < 20 && !renamed; i++) {
    await page.waitForTimeout(500);
    const afterEdit = await peerList(page);
    renamed = afterEdit.find((p) =>
      String(p.name).includes(runTag + "-renamed"),
    );
  }
  expect(renamed, "the edited name must surface in the peer list").toBeTruthy();
  // Preservation readback (F-16): the rename-only edit must not have
  // reset any other field to create-time defaults.
  expect(
    (renamed as { publicKey: string }).publicKey,
    "the public key must survive the edit",
  ).toBe(createdKey);
  expect(
    (renamed as { allowedIPs: string[] }).allowedIPs,
    "allowedIPs must survive the edit",
  ).toEqual([ident.ips]);
  expect(
    (renamed as { endpoint: string }).endpoint,
    "the endpoint must survive the edit",
  ).toBe(ident.endpoint);

  // DELETE: same id-scoped row (the stamp rides the row, not the name).
  await pageDeletePeer(page, createdId);
  const afterDelete = await peerList(page);
  // The run answers for ITS OWN record by ID — the old name-only check
  // once passed while the kernel/catalog record survived (live witness:
  // the 4d80a075 e2e leftover on A).
  expect(
    afterDelete.some((p) => String(p.id) === createdId),
    "the run's own peer must be gone by id after the page delete",
  ).toBe(false);
  // Preservation: EVERY peer present before the run survives with its
  // significant fields — the working neighbor is never collateral.
  for (const orig of before) {
    const kept = afterDelete.find((p) => String(p.id) === String(orig.id));
    expect(
      kept,
      `pre-existing peer ${String(orig.id).slice(0, 8)} must survive the run`,
    ).toBeTruthy();
    expect(kept?.publicKey, "publicKey must survive the run").toBe(
      orig.publicKey,
    );
    expect(kept?.allowedIPs, "allowedIPs must survive the run").toEqual(
      orig.allowedIPs,
    );
    expect(kept?.endpoint, "endpoint must survive the run").toBe(orig.endpoint);
    expect(kept?.name, "name must survive the run").toBe(orig.name);
  }
  console.log(
    "[row-actions] peer lifecycle: before=",
    beforeNames.length,
    "after=",
    afterDelete.length,
    "preserved=",
    before.length,
  );
});

test("installed: peer dialog cancel paths leave the list unchanged", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await login(page);
  const before = (await peerList(page))
    .map((p) => String(p.id))
    .sort()
    .join(",");

  await page.goto(BASE + "/#/tunnels/wireguard/peers", {
    waitUntil: "domcontentloaded",
  });
  await page.locator("main button", { hasText: "Create" }).first().click();
  await page.locator('main input[aria-label="Peer name"]').waitFor();
  await page
    .locator('main input[aria-label="Peer name"]')
    .fill("cancelled-peer");
  await page.locator("main button", { hasText: "Cancel" }).first().click();
  await page.waitForTimeout(1000);
  const after = (await peerList(page))
    .map((p) => String(p.id))
    .sort()
    .join(",");
  expect(after, "cancel must not create anything").toBe(before);
});

test("installed: WG server dialog opens with fields and cancel keeps state", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await login(page);
  await page.goto(BASE + "/#/tunnels/wireguard", {
    waitUntil: "domcontentloaded",
  });
  await expect(page.locator("h1")).toContainText("WireGuard Servers");
  await page.locator("main button", { hasText: "Edit" }).first().click();
  await page.waitForTimeout(800);
  // The edit dialog must expose the server form and cancel cleanly.
  await expect(
    page.locator("main button", { hasText: "Cancel" }).first(),
  ).toBeVisible();
  await page.locator("main button", { hasText: "Cancel" }).first().click();
  await page.waitForTimeout(600);
  await expect(page.locator("h1")).toContainText("WireGuard Servers");
});

test("installed: DHCP scope create and remove through the page", async ({
  page,
}) => {
  test.setTimeout(300_000);
  await login(page);
  await page.goto(BASE + "/#/dhcp/scopes", { waitUntil: "domcontentloaded" });
  await expect(page.locator("h1")).toContainText("DHCP Scopes");
  // The h1 renders before the observation loads ("Reading the
  // system…") — poll until the loader finishes before reading the
  // before-state (live witness: the immediate read raced the loader).
  await expect
    .poll(async () => await page.locator("main").textContent(), {
      timeout: 20_000,
      intervals: [500],
    })
    .not.toContain("Reading the system");
  // The observed row's identity is the LAN subnet (the managed render
  // masks the range into the serving LAN prefix), so "198.51.200.0/24"
  // is the row text and the compose selector. The flow is
  // self-contained: remove any existing scope first, then the create's
  // row appearance is the observable.
  const mainTextBefore = await page.locator("main").textContent();
  console.log(
    "[row-actions] dhcp before-state carries a scope row:",
    mainTextBefore?.includes("198.51.200.0/24"),
  );
  const backdrop = page.locator("main .v1-dialog-backdrop");

  const confirmChain = async () => {
    await expect(page.getByRole("button", { name: /^confirm/i })).toBeVisible({
      timeout: 90_000,
    });
    await page.getByRole("button", { name: /^confirm/i }).click();
    await page
      .locator("main button", { hasText: "Done" })
      .first()
      .click({ timeout: 30_000 })
      .catch(() => {});
  };

  if (mainTextBefore?.includes("198.51.200.0/24")) {
    // REMOVE the prior scope first so the create below is observable.
    await page
      .locator('[data-object-id="198.51.200.0/24"] button:has-text("Delete")')
      .first()
      .click();
    await backdrop.waitFor({ state: "visible", timeout: 8000 });
    await page.locator("main button", { hasText: "Validate & apply" }).click();
    await confirmChain();
    await expect
      .poll(async () => await page.locator("main").textContent(), {
        timeout: 30_000,
        intervals: [500],
      })
      .not.toContain("198.51.200.0/24");
    console.log("[row-actions] dhcp prior scope removed through the page");
  }

  // CREATE a scope over the client LAN: fill → apply → poll Confirm →
  // Confirm (dhcp.subnet is a Safe Apply kind — the single apply click
  // only stages; the row surfaces after the page-driven confirm).
  await page.locator("main button", { hasText: "Create" }).first().click();
  await page.locator('main input[aria-label="IPv4 CIDR"]').waitFor();
  await page
    .locator('main input[aria-label="IPv4 CIDR"]')
    .fill("198.51.200.0/24");
  const addrInputs = page.locator('main input[aria-label="IPv4 address"]');
  const n = await addrInputs.count();
  // The range is run-unique: an identical committed scope is refused
  // with "candidate has no changes" (data state, not a defect).
  const rangeHost = 131 + (Date.now() % 55);
  const vals = [
    `198.51.200.${rangeHost}`,
    `198.51.200.${rangeHost + 1}`,
    "198.51.200.190",
  ];
  for (let i = 0; i < Math.min(n, 3); i++) {
    await addrInputs.nth(i).fill(vals[i]);
  }
  await page.locator("main button", { hasText: "Validate & apply" }).click();
  await confirmChain();
  await expect
    .poll(async () => await page.locator("main").textContent(), {
      timeout: 30_000,
      intervals: [500],
    })
    .toContain("198.51.200.0/24");
  console.log("[row-actions] dhcp created scope surfaced:", rangeHost);

  // REMOVE the created scope through the page: the row's id-scoped
  // delete → apply → Confirm (the compose consumes the subnet id).
  await page
    .locator('[data-object-id="198.51.200.0/24"] button:has-text("Delete")')
    .first()
    .click();
  await backdrop.waitFor({ state: "visible", timeout: 8000 });
  await page.locator("main button", { hasText: "Validate & apply" }).click();
  await confirmChain();
  await expect
    .poll(async () => await page.locator("main").textContent(), {
      timeout: 30_000,
      intervals: [500],
    })
    .not.toContain("198.51.200.0/24");
});
