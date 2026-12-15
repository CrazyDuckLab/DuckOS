/**
 * Outcome correlation matrix (outputs/codex-handoff-bdfbf9a-reaccept
 * START-HERE item 1): the pending's disappearance correlates against
 * the journal's authoritative outcome tail; the operator's own receipt
 * is correlated to ITS transaction and superseded by fresh server
 * truth (recovery, a different pending, a retained outcome) — never a
 * global block.
 */
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";

afterEach(() => vi.restoreAllMocks());

function setup(initial: Record<string, unknown>) {
  let doc = initial;
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(
    async () =>
      ({
        ok: true,
        data: doc,
        age: 0,
      }) as never,
  );
  const hook = renderHook(() => useFrrTransaction(client));
  return {
    ...hook,
    setDoc: (next: Record<string, unknown>) => {
      doc = next;
    },
  };
}

const pendingA = {
  transaction: {
    wired: true,
    pending: true,
    pendingID: "A",
    pendingPhase: "awaiting-confirmation",
    deadline: new Date(Date.now() + 180_000).toISOString(),
    currentID: "before",
    outcomes: [],
  },
};

it("shows the server-proven commit when another operator confirms the pending", async () => {
  const h = setup(pendingA);
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: {
      wired: true,
      pending: false,
      currentID: "candidate-confirmed-by-other-operator",
      outcomes: [
        { id: "A", result: "committed", completedAt: new Date().toISOString() },
      ],
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("committed");
});

it("shows the server-proven rollback when the expiry handler resolves the pending", async () => {
  const h = setup(pendingA);
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: {
      wired: true,
      pending: false,
      outcomes: [
        {
          id: "A",
          result: "rolled-back",
          completedAt: new Date().toISOString(),
        },
      ],
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("rolled-back");
});

it("resolves neutrally when the journal retained no outcome", async () => {
  const h = setup(pendingA);
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: { wired: true, pending: false, currentID: "moved-on" },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("resolved");
  expect(h.result.current.state.deadline).toBeNull();
});

it("keeps the apply receipt's pending when the follow-up read races the journal write", async () => {
  const h = setup({
    transaction: { wired: true, pending: false, outcomes: [] },
  });
  // The apply receipt admits the transaction before any status read.
  await act(async () => {
    h.result.current.adopt({
      id: "adopted-1",
      deadline: new Date(Date.now() + 120_000).toISOString(),
    });
  });
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
  await act(async () => {
    await h.result.current.refresh();
  });
  // No counter-evidence: the receipt stays authoritative.
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
});

it("drops a stale pre-receipt response and keeps the local receipt", async () => {
  const h = setup(pendingA);
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  await act(async () => {
    await h.result.current.confirm();
  });
  expect(h.result.current.state.phase).toBe("committed");
  // A response fetched before the receipt (still showing the pending)
  // must not undo it — the mock always returns the pending doc.
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("committed");
});

it("adopts a new pending from another session after a local receipt", async () => {
  const h = setup(pendingA);
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  await act(async () => {
    await h.result.current.confirm();
  });
  expect(h.result.current.state.phase).toBe("committed");
  h.setDoc({
    transaction: {
      wired: true,
      pending: true,
      pendingID: "B-from-another-session",
      pendingPhase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 120_000).toISOString(),
      outcomes: [
        { id: "A", result: "committed", completedAt: new Date().toISOString() },
      ],
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
  expect(h.result.current.state.id).toBe("B-from-another-session");
});
