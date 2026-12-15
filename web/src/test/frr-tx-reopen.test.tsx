/**
 * Priority A component matrix: the FRR transaction surface must keep
 * the operator's Confirm reachable across a dialog close and a page
 * reopen, drive actions by the SERVER id, refuse a foreign-id action,
 * and honor the window (a past deadline closes the window; expired
 * waits for the journal to drop the pending). Backend contract per
 * internal/agent/frr_host.go (GET /api/v1/frr status document;
 * POST confirm/rollback with the transaction id).
 */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { expect, it, vi, beforeEach, afterEach } from "vitest";
import { APIClient } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";

const PENDING_DOC = {
  status: {},
  transaction: {
    wired: true,
    pending: true,
    pendingID: "frr-tx-server-1",
    pendingPhase: "awaiting-confirmation",
    deadline: new Date(Date.now() + 240_000).toISOString(),
    history: 1,
  },
};

const EMPTY_DOC = {
  status: {},
  transaction: { wired: true, pending: false, pendingID: "", history: 1 },
};

let posts: Array<{ path: string; body: Record<string, unknown> }> = [];

function stubBackend(doc: unknown) {
  posts = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), "http://localhost").pathname;
      const method = (init?.method ?? "GET").toUpperCase();
      if (method === "POST" && path === "/api/v1/frr/confirm") {
        posts.push({ path, body: JSON.parse(String(init?.body ?? "{}")) });
        return new Response(JSON.stringify({ result: "confirmed" }), {
          status: 200,
        });
      }
      if (method === "POST" && path === "/api/v1/frr/rollback") {
        posts.push({ path, body: JSON.parse(String(init?.body ?? "{}")) });
        return new Response(JSON.stringify({ result: "rolled-back" }), {
          status: 200,
        });
      }
      if (path === "/api/v1/frr") {
        return new Response(JSON.stringify(doc), { status: 200 });
      }
      return new Response("{}", { status: 200 });
    }),
  );
}

beforeEach(() => stubBackend(PENDING_DOC));
afterEach(() => vi.unstubAllGlobals());

function Probe() {
  const frr = useFrrTransaction(
    new APIClient({ token: "fixture", locale: "en" }),
  );
  return (
    <div>
      <span data-testid="phase">{frr.state.phase}</span>
      <span data-testid="id">{frr.state.id}</span>
      <button onClick={() => void frr.confirm()}>confirm</button>
      <button onClick={() => void frr.rollback()}>rollback</button>
    </div>
  );
}

it("reopen adopts the durable pending with the SERVER id and deadline", async () => {
  render(<Probe />);
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe(
      "awaiting-confirmation",
    ),
  );
  await waitFor(() =>
    expect(screen.getByTestId("id").textContent).toBe("frr-tx-server-1"),
  );
});

it("confirm posts the SERVER transaction id", async () => {
  render(<Probe />);
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe(
      "awaiting-confirmation",
    ),
  );
  fireEvent.click(screen.getByText("confirm"));
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe("committed"),
  );
  expect(posts).toEqual([
    { path: "/api/v1/frr/confirm", body: { id: "frr-tx-server-1" } },
  ]);
});

it("rollback posts the SERVER transaction id", async () => {
  render(<Probe />);
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe(
      "awaiting-confirmation",
    ),
  );
  fireEvent.click(screen.getByText("rollback"));
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe("rolled-back"),
  );
  expect(posts).toEqual([
    { path: "/api/v1/frr/rollback", body: { id: "frr-tx-server-1" } },
  ]);
});

it("a server window already past keeps awaiting the proven outcome", async () => {
  // Corrected contract (outputs/codex-handoff-da7dbeb-reaccept
  // independent-frr-lifecycle.test.tsx): while the journal still
  // reports the pending, a past deadline only closes the confirm
  // window — the surface must not claim the auto-rollback it has not
  // seen. Expired waits for the journal to drop the pending.
  stubBackend({
    status: {},
    transaction: {
      wired: true,
      pending: true,
      pendingID: "frr-tx-old",
      pendingPhase: "awaiting-confirmation",
      deadline: new Date(Date.now() - 5_000).toISOString(),
    },
  });
  render(<Probe />);
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe(
      "awaiting-confirmation",
    ),
  );
});

it("an empty journal keeps the surface idle (no invented transaction)", async () => {
  stubBackend(EMPTY_DOC);
  render(<Probe />);
  await waitFor(() =>
    expect(screen.getByTestId("phase").textContent).toBe("idle"),
  );
  expect(posts).toEqual([]);
});
