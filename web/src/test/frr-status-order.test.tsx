/**
 * Status-order matrix (outputs/codex-handoff-8ddb19c-reaccept
 * START-HERE item 2): the checks related to the one cause — the order
 * of overlapping GET /api/v1/frr responses against the local
 * acceptances of the REAL hook. The independent reproduction lives in
 * independent-frr-status-order.test.tsx; these pin the same ordering
 * for pending / recovery / outcome documents, the local-acceptance
 * barriers (apply receipt, Confirm, reset, unmount), the receipt
 * protection that must survive, and the failed-read policy.
 */
import { act, renderHook, waitFor } from "@testing-library/react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient, type FetchResult } from "../api/client";
import { ConfiguratorShell } from "../configurators/ConfiguratorShell";
import { useFrrTransaction } from "../state/frrTx";
import type { SafeApplyApi } from "../state/safeApply";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

type Answer = FetchResult<unknown> | Promise<FetchResult<unknown>>;

const ok = (data: unknown): FetchResult<unknown> =>
  ({ ok: true, data, age: 0 }) as FetchResult<unknown>;
const fail = (message: string): FetchResult<unknown> =>
  ({ ok: false, reason: "network", message }) as FetchResult<unknown>;

function pending(id: string) {
  return {
    transaction: {
      wired: true,
      pending: true,
      pendingID: id,
      pendingPhase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 180_000).toISOString(),
      currentID: "before",
      outcomes: [],
    },
  };
}
const outcome = (id: string, result: string) => ({
  id,
  result,
  completedAt: new Date().toISOString(),
});
function noPending(outcomes: unknown[] = []) {
  return {
    transaction: { wired: true, pending: false, currentID: "after", outcomes },
  };
}
const recovery = { transaction: { wired: true, recoveryRequired: true } };

/** A read the test holds in flight and completes by hand. */
function deferred() {
  let resolve!: (value: FetchResult<unknown>) => void;
  const promise = new Promise<FetchResult<unknown>>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

/** The REAL hook over a scripted client: `answer` serves every read. */
function setup(initial: () => Answer) {
  let answer = initial;
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(async () => answer());
  const h = renderHook(() => useFrrTransaction(client));
  return {
    ...h,
    client,
    answerWith: (next: () => Answer) => {
      answer = next;
    },
  };
}

const settle = () => act(async () => {});

it("an older overlapping read cannot revive a pending the newer outcome already resolved", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() => expect(h.result.current.state.id).toBe("A"));
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  // The newer read lands the server-proven outcome first.
  h.answerWith(() => ok(noPending([outcome("A", "rolled-back")])));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("rolled-back");
  // The older read (a snapshot of the pending) arrives last.
  await act(async () => {
    older.resolve(ok(pending("A")));
    await old;
  });
  expect(h.result.current.state.phase).toBe("rolled-back");
  expect(h.result.current.state.deadline).toBeNull();
});

it("an older overlapping read cannot un-latch recovery", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  h.answerWith(() => ok(recovery));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("recovery-required");
  await act(async () => {
    older.resolve(ok(pending("A")));
    await old;
  });
  expect(h.result.current.state.phase).toBe("recovery-required");
});

it("an older overlapping recovery latch does not displace the newer pending", async () => {
  const h = setup(() => ok(recovery));
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("recovery-required"),
  );
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  // The agent reopened the journal: the newer read sees a pending.
  h.answerWith(() => ok(pending("B")));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.id).toBe("B");
  await act(async () => {
    older.resolve(ok(recovery));
    await old;
  });
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
  expect(h.result.current.state.id).toBe("B");
});

it("a read started before the apply receipt cannot replace the adopted transaction", async () => {
  const h = setup(() => ok(noPending()));
  await waitFor(() => expect(h.client.fetch).toHaveBeenCalledTimes(1));
  await settle();
  const foreign = deferred();
  const latched = deferred();
  let oldForeign!: Promise<void>;
  let oldLatched!: Promise<void>;
  h.answerWith(() => foreign.promise);
  await act(async () => {
    oldForeign = h.result.current.refresh();
  });
  h.answerWith(() => latched.promise);
  await act(async () => {
    oldLatched = h.result.current.refresh();
  });
  // The operator's own apply is accepted.
  await act(async () => {
    h.result.current.adopt({
      id: "own-apply",
      deadline: new Date(Date.now() + 120_000).toISOString(),
    });
  });
  expect(h.result.current.state.id).toBe("own-apply");
  // Both pre-receipt reads land AFTER it: another session's older
  // pending and a stale recovery latch both predate the receipt — the
  // accepted write itself proves the journal is open.
  await act(async () => {
    foreign.resolve(ok(pending("another-session")));
    await oldForeign;
  });
  expect(h.result.current.state.id).toBe("own-apply");
  await act(async () => {
    latched.resolve(ok(recovery));
    await oldLatched;
  });
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
  expect(h.result.current.state.id).toBe("own-apply");
});

it("a read started before Confirm cannot reopen the window while the POST is in flight", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  const post = deferred();
  vi.spyOn(h.client, "frrConfirm").mockImplementation(() => post.promise);
  let confirming!: Promise<FetchResult<unknown>>;
  await act(async () => {
    confirming = h.result.current.confirm();
  });
  expect(h.result.current.state.phase).toBe("confirming");
  // The pre-click snapshot of the SAME pending lands mid-flight: it
  // must not put the window back to awaiting (no second Confirm).
  await act(async () => {
    older.resolve(ok(pending("A")));
    await old;
  });
  expect(h.result.current.state.phase).toBe("confirming");
  await act(async () => {
    post.resolve(ok({ result: "confirmed" }));
    await confirming;
  });
  expect(h.result.current.state.phase).toBe("committed");
});

it("a read started before Rollback keeps the action's phase", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  // The rollback POST shares the client's fetch: the next call is the
  // action itself, held in flight.
  const post = deferred();
  h.answerWith(() => post.promise);
  let rolling!: Promise<FetchResult<unknown>>;
  await act(async () => {
    rolling = h.result.current.rollback();
  });
  expect(h.result.current.state.phase).toBe("rolling-back");
  await act(async () => {
    older.resolve(ok(pending("A")));
    await old;
  });
  expect(h.result.current.state.phase).toBe("rolling-back");
  await act(async () => {
    post.resolve(ok({ result: "rolled-back" }));
    await rolling;
  });
  expect(h.result.current.state.phase).toBe("rolled-back");
});

it("reset invalidates the reads in flight", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() => expect(h.result.current.state.deadline).not.toBeNull());
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  await act(async () => {
    h.result.current.reset();
  });
  expect(h.result.current.state.phase).toBe("idle");
  expect(h.result.current.state.deadline).toBeNull();
  await act(async () => {
    older.resolve(ok(pending("A")));
    await old;
  });
  expect(h.result.current.state.phase).toBe("idle");
  expect(h.result.current.state.id).toBe("");
  expect(h.result.current.state.deadline).toBeNull();
});

it("an unmount invalidates the reads in flight — no orphaned countdown", async () => {
  const first = deferred();
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(() => first.promise);
  const setIntervalSpy = vi.spyOn(window, "setInterval");
  // Only the hook's own timers count: the countdown ticks every 1000
  // ms, the bounded poll every 5000 (testing-library's waitFor uses
  // its own 50 ms interval).
  const hookTimers = () =>
    setIntervalSpy.mock.calls.filter(([, ms]) => ms === 1000 || ms === 5000)
      .length;
  const h = renderHook(() => useFrrTransaction(client));
  await waitFor(() => expect(client.fetch).toHaveBeenCalledTimes(1));
  h.unmount();
  expect(hookTimers()).toBe(0);
  // The mount read lands after the unmount with a live pending.
  await act(async () => {
    first.resolve(ok(pending("A")));
    await first.promise;
    await settle();
  });
  // Before the fix the late response started a countdown interval
  // nobody could clear.
  expect(hookTimers()).toBe(0);
});

it("the receipt protection survives: a same-pending snapshot after a local Confirm never undoes it", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  // A read started INSIDE the action's window (after the POST went
  // out) is not behind the barrier — the receipt rule covers it.
  const inWindow = deferred();
  const post = deferred();
  vi.spyOn(h.client, "frrConfirm").mockImplementation(() => post.promise);
  let confirming!: Promise<FetchResult<unknown>>;
  await act(async () => {
    confirming = h.result.current.confirm();
  });
  let read!: Promise<void>;
  h.answerWith(() => inWindow.promise);
  await act(async () => {
    read = h.result.current.refresh();
  });
  await act(async () => {
    post.resolve(ok({ result: "confirmed" }));
    await confirming;
  });
  expect(h.result.current.state.phase).toBe("committed");
  await act(async () => {
    inWindow.resolve(ok(pending("A")));
    await read;
  });
  expect(h.result.current.state.phase).toBe("committed");
});

it("the latest failed read keeps the last proven phase and surfaces the communication error", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() => expect(h.result.current.state.deadline).not.toBeNull());
  const deadline = h.result.current.state.deadline;
  h.answerWith(() => fail("The API at /api/v1/frr did not respond."));
  await act(async () => {
    await h.result.current.refresh();
  });
  // A failed read is never a rollback, an expiry or a cleared view.
  expect(h.result.current.state.phase).toBe("awaiting-confirmation");
  expect(h.result.current.state.id).toBe("A");
  expect(h.result.current.state.deadline).toBe(deadline);
  expect(h.result.current.state.error).toBe(
    "The API at /api/v1/frr did not respond.",
  );
  // The next applied read clears it.
  h.answerWith(() => ok(pending("A")));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.error).toBeNull();
});

it("a failed read superseded by a newer applied response is dropped silently", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() => expect(h.result.current.state.id).toBe("A"));
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  h.answerWith(() => ok(pending("B")));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.id).toBe("B");
  // The older read fails after the newer one landed: the channel is
  // proven, nothing to surface.
  await act(async () => {
    older.resolve(fail("The API at /api/v1/frr did not respond."));
    await old;
  });
  expect(h.result.current.state.error).toBeNull();
  expect(h.result.current.state.id).toBe("B");
});

it("a failed latest read does not block an older in-flight success", async () => {
  const h = setup(() => ok(pending("A")));
  await waitFor(() => expect(h.result.current.state.id).toBe("A"));
  const older = deferred();
  let old!: Promise<void>;
  h.answerWith(() => older.promise);
  await act(async () => {
    old = h.result.current.refresh();
  });
  h.answerWith(() => fail("The API at /api/v1/frr did not respond."));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.error).not.toBeNull();
  // The failure advanced nothing: the older SUCCESS stays the freshest
  // observation and applies (here with the proven outcome by id).
  await act(async () => {
    older.resolve(ok(noPending([outcome("A", "committed")])));
    await old;
  });
  expect(h.result.current.state.phase).toBe("committed");
  expect(h.result.current.state.error).toBeNull();
});

it("an unreadable status on an idle surface claims no transaction", async () => {
  const h = setup(() => fail("The API at /api/v1/frr did not respond."));
  await waitFor(() => expect(h.client.fetch).toHaveBeenCalledTimes(1));
  await settle();
  // Nothing is invented from a failed read: no pending, no countdown.
  expect(h.result.current.state.phase).toBe("idle");
  expect(h.result.current.state.id).toBe("");
  expect(h.result.current.state.deadline).toBeNull();
  // The failure is recorded; the shell shows the FRR surface only once
  // a transaction is known, and the server's refusal speaks at apply.
  expect(h.result.current.state.error).toBe(
    "The API at /api/v1/frr did not respond.",
  );
  h.answerWith(() => ok(noPending()));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.error).toBeNull();
  expect(h.result.current.state.phase).toBe("idle");
});

it("the communication failure renders through the existing error pill and leaves the actions intact", async () => {
  let answer: Answer = ok(pending("frr-tx-server-9"));
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(async () => answer);
  const api = {
    refreshStatus: vi.fn(),
    state: { phase: "idle" },
  } as unknown as SafeApplyApi;
  function Harness() {
    const frr = useFrrTransaction(client);
    return (
      <>
        <ConfiguratorShell
          api={api}
          client={client}
          buildIntent={() => ({ objects: [] })}
          canApply
          actionTitle="Route map"
          form={null}
          onClose={() => {}}
          suppressSafeApply
          direct={{ label: "Validate & apply", action: async () => ok({}) }}
          frr={frr}
        />
        <button onClick={() => void frr.refresh()}>re-read</button>
      </>
    );
  }
  render(<Harness />);
  await waitFor(() =>
    expect(screen.getByTestId("frr-confirm")).toBeInTheDocument(),
  );
  expect(screen.queryByRole("status")).toBeNull();
  answer = fail("A DuckOS service is unavailable right now.");
  await act(async () => {
    fireEvent.click(screen.getByText("re-read"));
  });
  const pill = await screen.findByRole("status");
  expect(pill).toHaveAttribute("data-state", "bad");
  expect(pill.textContent).toBe("A DuckOS service is unavailable right now.");
  // Last proven phase untouched: the pending and its actions stay.
  expect(screen.getByTestId("frr-confirm")).toBeEnabled();
  expect(screen.getByTestId("frr-confirm")).toHaveTextContent("Confirm");
  answer = ok(pending("frr-tx-server-9"));
  await act(async () => {
    fireEvent.click(screen.getByText("re-read"));
  });
  await waitFor(() => expect(screen.queryByRole("status")).toBeNull());
  expect(screen.getByTestId("frr-confirm")).toBeEnabled();
});
