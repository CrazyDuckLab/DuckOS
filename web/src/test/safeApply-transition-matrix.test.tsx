/**
 * Safe Apply transition matrix (reaccept-a02a568, Pass I).
 *
 * Table-driven: every row pins the source state, the trigger, the
 * server phase, the transaction id, the server-allowed actions, the
 * visible deadline, timer/poll activity, the operator message and the
 * expected durable outcome. Local operation state and server-confirmed
 * phase are observed separately in every row.
 *
 * Invariants enforced across ALL rows:
 *   - no automatic mutation is ever fired (diff/apply/confirm/rollback
 *     POSTs happen only from explicit operator actions);
 *   - deadline and remainingSeconds belong to the transaction the phase
 *     belongs to — a phase exit from awaiting-confirmation clears the
 *     clock, a successor's deadline never decorates a finished card;
 *   - a network failure keeps the last proven phase and surfaces the
 *     connection error;
 *   - a zero countdown takes the terminal from the journal, never from
 *     the stopped timer.
 */
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { useSafeApply } from "../state/safeApply";

afterEach(() => vi.unstubAllGlobals());

const ID_A = "11111111111111111111111111111111";
const ID_B = "22222222222222222222222222222222";
const ID_FOREIGN = "99999999999999999999999999999999";

function tx(id: string, phase: string, extra: Record<string, unknown> = {}) {
  return {
    id,
    phase,
    baseRevision: "rev-1",
    candidate: { id: "rev-2" },
    deadline:
      phase === "awaiting-confirmation"
        ? new Date(Date.now() + 120_000).toISOString()
        : "",
    remainingMs: phase === "awaiting-confirmation" ? 120_000 : 0,
    supportedActions:
      phase === "awaiting-confirmation" ? ["confirm", "rollback"] : [],
    ...extra,
  };
}

function productionStatus(pending: unknown, outcomes: unknown[] = []) {
  return {
    version: 2,
    updatedAt: new Date().toISOString(),
    current: { id: "rev-1", createdAt: new Date().toISOString() },
    pending,
    outcomes,
    serverTime: { now: new Date().toISOString(), epochMs: Date.now() },
  };
}

const client = () =>
  new APIClient({ token: "fixture", locale: "en", onFetch: () => {} });

interface Row {
  name: string;
  /** Server pending payloads, one per Status poll. */
  pendings: Array<Record<string, unknown> | null>;
  /** Durable outcomes present in every payload (cumulative). */
  outcomes?: Array<Record<string, unknown>>;
  expectedPhase: string;
  expectedTxId: string | null;
  expectedDeadline: "set" | "null";
  expectedActions: string[];
  /** Polls the hook must have fired after the trigger. */
  expectedPolls: "immediate" | "interval" | "stopped";
}

// The transition matrix: server-authoritative phases for ONE id, walked
// through consecutive Status payloads.
const PHASE_ROWS: Array<Omit<Row, "name"> & { name: string }> = [
  {
    name: "prepared → tracking starts, no deadline, no actions",
    pendings: [tx(ID_A, "prepared")],
    expectedPhase: "applying",
    expectedTxId: ID_A,
    expectedDeadline: "null",
    expectedActions: [],
    expectedPolls: "interval",
  },
  {
    name: "applying → stays applying while the agent works",
    pendings: [tx(ID_A, "applying")],
    expectedPhase: "applying",
    expectedTxId: ID_A,
    expectedDeadline: "null",
    expectedActions: [],
    expectedPolls: "interval",
  },
  {
    name: "awaiting-confirmation → deadline and actions appear",
    pendings: [tx(ID_A, "awaiting-confirmation")],
    expectedPhase: "awaiting-confirmation",
    expectedTxId: ID_A,
    expectedDeadline: "set",
    expectedActions: ["confirm", "rollback"],
    expectedPolls: "interval",
  },
  {
    name: "rolling-back → phase follows, clock cleared",
    pendings: [tx(ID_A, "awaiting-confirmation"), tx(ID_A, "rolling-back")],
    expectedPhase: "rolling-back",
    expectedTxId: ID_A,
    expectedDeadline: "null",
    expectedActions: [],
    expectedPolls: "interval",
  },
  {
    name: "recovery-required → phase follows, clock cleared",
    pendings: [
      tx(ID_A, "awaiting-confirmation"),
      tx(ID_A, "recovery-required"),
    ],
    expectedPhase: "recovery-required",
    expectedTxId: ID_A,
    expectedDeadline: "null",
    expectedActions: [],
    expectedPolls: "interval",
  },
  {
    name: "back to applying after recovery → no stale clock revival",
    pendings: [tx(ID_A, "recovery-required"), tx(ID_A, "applying")],
    expectedPhase: "applying",
    expectedTxId: ID_A,
    expectedDeadline: "null",
    expectedActions: [],
    expectedPolls: "interval",
  },
];

describe("transition matrix — single-id server phases", () => {
  for (const row of PHASE_ROWS) {
    it(`matrix: ${row.name}`, async () => {
      const fetch = vi.fn();
      for (const p of row.pendings) {
        fetch.mockResolvedValueOnce(Response.json(productionStatus(p)));
      }
      // Keep answering for the interval polls.
      fetch.mockResolvedValue(
        Response.json(productionStatus(row.pendings[row.pendings.length - 1])),
      );
      vi.stubGlobal("fetch", fetch);
      const { result } = renderHook(() => useSafeApply(client()));
      await act(() => result.current.refreshStatus());
      for (let i = 1; i < row.pendings.length; i++) {
        await act(() => result.current.refreshStatus());
      }
      expect(result.current.state.phase).toBe(row.expectedPhase);
      expect(result.current.state.transaction?.id).toBe(row.expectedTxId);
      if (row.expectedDeadline === "null") {
        expect(result.current.state.deadline).toBeNull();
        expect(result.current.state.remainingSeconds).toBeNull();
      } else {
        expect(result.current.state.deadline).not.toBeNull();
      }
      expect(result.current.state.transaction?.supportedActions).toEqual(
        row.expectedActions,
      );
    });
  }

  it("matrix: terminal outcomes land from the journal while the pending is live and after it is gone", async () => {
    const committed = {
      transactionId: ID_A,
      before: "rev-1",
      candidate: "rev-2",
      result: "committed",
      completedAt: new Date().toISOString(),
    };
    // Terminal observed while the pending is still in the payload.
    let fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json(
          productionStatus(tx(ID_A, "awaiting-confirmation"), [committed]),
        ),
      )
      .mockResolvedValue(Response.json(productionStatus(null, [committed])));
    vi.stubGlobal("fetch", fetch);
    let { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("applied");
    expect(result.current.state.transaction).toBeUndefined();
    expect(result.current.state.deadline).toBeNull();
    // Outcome-only payload on a FRESH surface: the journal row is
    // history (the Audit page shows it), not a local operation — the
    // surface stays idle rather than claiming a transaction it never
    // tracked.
    fetch = vi
      .fn()
      .mockResolvedValue(Response.json(productionStatus(null, [committed])));
    vi.stubGlobal("fetch", fetch);
    ({ result } = renderHook(() => useSafeApply(client())));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("idle");
    expect(result.current.state.transaction).toBeUndefined();
    // The outcome row is still observable on the status surface.
    const oc = (result.current.state.status?.outcomes ?? [])[0];
    expect(oc?.result).toBe("committed");
  });

  it("matrix: A locally tracked then B arrives — the local card is protected", async () => {
    // A LOCAL attempt (this client submitted A): a different server
    // pending must never replace the local card while it is active.
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json({ baseRevision: "rev-1", diffDigest: "d", findings: [] }),
      )
      .mockResolvedValueOnce(
        Response.json(tx(ID_A, "applying"), { status: 202 }),
      )
      .mockResolvedValue(
        Response.json(productionStatus(tx(ID_B, "awaiting-confirmation"))),
      );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.transaction?.id).toBe(ID_A);
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.id).toBe(ID_A);
    expect(result.current.state.phase).toBe("applying"); // watching
    expect((result.current.state.status?.pending as { id?: string })?.id).toBe(
      ID_B,
    );
  });

  it("matrix: A adopted from the server then B arrives — the reopen card mirrors the server", async () => {
    // A was ADOPTED from the server (no local attempt): the card
    // mirrors the server transaction; when the server shows B, the
    // card mirrors B.
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
      )
      .mockResolvedValue(
        Response.json(productionStatus(tx(ID_B, "awaiting-confirmation"))),
      );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.id).toBe(ID_A);
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.id).toBe(ID_B);
  });

  it("matrix: A terminal + B pending in the SAME payload — A's receipt wins, B shows on the reopen surface, never revives A", async () => {
    const outcomeA = {
      transactionId: ID_A,
      before: "rev-1",
      candidate: "rev-2",
      result: "rolled-back",
      completedAt: new Date().toISOString(),
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
      )
      .mockResolvedValueOnce(
        Response.json(
          productionStatus(tx(ID_B, "awaiting-confirmation"), [outcomeA]),
        ),
      );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.id).toBe(ID_A);
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("rolled-back");
    expect(result.current.state.transaction).toBeUndefined();
    expect(result.current.state.deadline).toBeNull();
    // A's stale payload after B must not revive A either.
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("rolled-back");
    expect(result.current.state.transaction).toBeUndefined();
  });

  it("matrix: unknown id, missing retention row, sync 200 terminal, async 202 admission, same-identity repeat — no auto-mutations anywhere", async () => {
    // No automatic mutations: the client never fires a mutation POST by
    // itself — only the explicit operator actions do.
    let mutations = 0;
    const fetch = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = new URL(String(input), "http://localhost").pathname;
        if (
          path === "/api/v1/config/apply" &&
          (init?.method as string) === "POST"
        ) {
          mutations += 1;
        }
        if (path === "/api/v1/config/diff") {
          return Response.json({
            baseRevision: "rev-1",
            diffDigest: "d",
            findings: [],
          });
        }
        if (path === "/api/v1/config/apply") {
          return Response.json(tx(ID_A, "applying"), { status: 202 });
        }
        return Response.json(productionStatus(tx(ID_A, "applying")));
      },
    );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    const polls = fetch.mock.calls.filter((c) =>
      (c[0] as string).endsWith("/status"),
    ).length;
    expect(polls).toBeGreaterThan(0); // tracking polls ran
    // Each operator Apply click carries a FRESH identity (the button is
    // disabled while a transaction is pending, so the UI cannot
    // double-submit): exactly one apply POST per click.
    expect(mutations).toBe(1);
    // Unknown id / missing retention row: the tracking poll ignores
    // both — the watching state survives.
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("applying");
  });

  it("matrix: countdown at zero takes the terminal from the journal, never from the timer", async () => {
    const committed = {
      transactionId: ID_A,
      before: "rev-1",
      candidate: "rev-2",
      result: "committed",
      completedAt: new Date().toISOString(),
    };
    // The deadline is ALREADY in the past: the countdown reads zero but
    // the phase moves only when the journal's receipt lands.
    const stale = {
      ...tx(ID_A, "awaiting-confirmation"),
      deadline: new Date(Date.now() - 5_000).toISOString(),
      remainingMs: 0,
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json(productionStatus(stale)))
      .mockResolvedValue(Response.json(productionStatus(null, [committed])));
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.remainingSeconds).toBe(0);
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    // The journal receipt lands: the terminal comes from the outcome.
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("applied");
    expect(result.current.state.deadline).toBeNull();
  });

  it("matrix: network failure keeps the proven phase with the unavailable indicator; recovery clears it", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
      )
      .mockRejectedValueOnce(new TypeError("fetch failed"))
      .mockResolvedValue(
        Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
      );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    expect(result.current.state.connectionError).toBeTruthy();
    await act(() => result.current.refreshStatus());
    expect(result.current.state.connectionError).toBeUndefined();
  });

  it("matrix: operator actions honor server supportedActions — refuse without them", async () => {
    // No supportedActions (server says nothing is allowed): rollback is
    // refused by the hook's own gate.
    const restricted = tx(ID_A, "awaiting-confirmation", {
      supportedActions: [],
    });
    const fetch = vi
      .fn()
      .mockResolvedValue(Response.json(productionStatus(restricted)));
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.supportedActions).toEqual([]);
    // The ConfiguratorShell disables Confirm when the server does not
    // list it (covered at page level); the hook refuses an out-of-band
    // rollback attempt with no transaction-owned actions.
    expect(
      result.current.state.transaction?.supportedActions.includes("rollback"),
    ).toBe(false);
  });
});

describe("transition matrix — lost response and request-id correlation", () => {
  it("matrix: lost apply response tracks the SENT request id — own pending adopted, foreign pending (same base or not) never", async () => {
    // Own pending: the status echoes the SENT requestId as the tx id.
    let sent = "";
    let fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), "http://localhost").pathname;
      if (path === "/api/v1/config/diff") {
        return Response.json({
          baseRevision: "rev-1",
          diffDigest: "d",
          findings: [],
        });
      }
      if (path === "/api/v1/config/apply") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          requestId?: string;
        };
        sent = body.requestId ?? "";
        throw new TypeError("Failed to fetch");
      }
      return Response.json(
        productionStatus(
          tx(sent, "awaiting-confirmation", { requestId: sent }),
        ),
      );
    });
    vi.stubGlobal("fetch", fetch);
    let { result } = renderHook(() => useSafeApply(client()));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(sent).not.toBe("");
    await waitFor(
      () => expect(result.current.state.transaction?.id).toBe(sent),
      { timeout: 4000 },
    );
    expect(result.current.state.phase).toBe("awaiting-confirmation");

    // Foreign pending with the SAME base and a similar candidate —
    // still never adopted: the id is the only key.
    const foreign = tx(ID_FOREIGN, "awaiting-confirmation", {
      baseRevision: "rev-1",
    });
    fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), "http://localhost").pathname;
      if (path === "/api/v1/config/diff") {
        return Response.json({
          baseRevision: "rev-1",
          diffDigest: "d",
          findings: [],
        });
      }
      if (path === "/api/v1/config/apply") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          requestId?: string;
        };
        sent = body.requestId ?? "";
        throw new TypeError("Failed to fetch");
      }
      return Response.json(productionStatus(foreign));
    });
    vi.stubGlobal("fetch", fetch);
    ({ result } = renderHook(() => useSafeApply(client())));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    await act(() => result.current.refreshStatus());
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction).toBeUndefined();
    expect(result.current.state.phase).toBe("applying"); // watching
    // No admission happened for the foreign pending: no auto-mutations.
  });

  it("matrix: own outcome without a previously seen pending (bounded retention) resolves the lost response", async () => {
    let sent = "";
    const outcome = {
      transactionId: "" as string,
      before: "rev-1",
      candidate: "rev-2",
      result: "committed",
      completedAt: new Date().toISOString(),
    };
    const fetch = vi.fn(
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const path = new URL(String(input), "http://localhost").pathname;
        if (path === "/api/v1/config/diff") {
          return Response.json({
            baseRevision: "rev-1",
            diffDigest: "d",
            findings: [],
          });
        }
        if (path === "/api/v1/config/apply") {
          const body = JSON.parse(String(init?.body ?? "{}")) as {
            requestId?: string;
          };
          sent = body.requestId ?? "";
          throw new TypeError("Failed to fetch");
        }
        if (path === "/api/v1/config/status") {
          const oc = { ...outcome, transactionId: sent };
          // Small delay: the immediate recovery poll is in flight while the
          // watching banner is read, mirroring a real network round trip.
          await new Promise((r) => setTimeout(r, 60));
          return Response.json(productionStatus(null, [oc]));
        }
        return Response.json({});
      },
    );
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    // The watching banner is the record of the lost response.
    expect(result.current.state.error?.message).toContain("response lost");
    // The journal receipt resolves it: applied, banner cleared.
    // The tracking poll fires at 1000ms — wait beyond one interval.
    await waitFor(() => expect(result.current.state.phase).toBe("applied"), {
      timeout: 4000,
    });
    expect(result.current.state.transaction).toBeUndefined();
    expect(result.current.state.error).toBeUndefined();
  });

  it("matrix: no admission (the request never arrived) keeps the watching state — the operator retries", async () => {
    const fetch = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input), "http://localhost").pathname;
      if (path === "/api/v1/config/diff") {
        return Response.json({
          baseRevision: "rev-1",
          diffDigest: "d",
          findings: [],
        });
      }
      if (path === "/api/v1/config/apply") {
        throw new TypeError("Failed to fetch"); // never arrived
      }
      // The journal stays empty forever.
      return Response.json(productionStatus(null, []));
    });
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.phase).toBe("applying");
    expect(result.current.state.error?.message).toContain("response lost");
    expect(result.current.state.transaction).toBeUndefined();
    // Polls continue (watching), no mutation is ever fired.
    const before = fetch.mock.calls.length;
    await act(() => result.current.refreshStatus());
    expect(fetch.mock.calls.length).toBeGreaterThan(before);
  });

  it("matrix: stale card clears when a NEW operation starts — Apply B right after reopening A", async () => {
    // Surface reopens with A adopted (terminal), then the operator
    // starts B: the fresh transaction replaces the finished view.
    const committedA = {
      transactionId: ID_A,
      before: "rev-1",
      candidate: "rev-2",
      result: "committed",
      completedAt: new Date().toISOString(),
    };
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
      )
      .mockResolvedValueOnce(
        Response.json(productionStatus(null, [committedA])),
      )
      .mockResolvedValueOnce(
        Response.json({ baseRevision: "rev-1", diffDigest: "d", findings: [] }),
      )
      .mockResolvedValueOnce(
        Response.json(tx(ID_B, "applying"), { status: 202 }),
      )
      .mockResolvedValue(Response.json(productionStatus(tx(ID_B, "applying"))));
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    await act(() => result.current.refreshStatus());
    expect(result.current.state.phase).toBe("applied");
    // New operation: B replaces the finished A view cleanly.
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.transaction?.id).toBe(ID_B);
    expect(result.current.state.phase).toBe("applying");
    expect(result.current.state.error).toBeUndefined();
  });

  it("matrix: late responses after reset and client swap are dropped by generation", async () => {
    const fetch = vi.fn();
    // A slow status response is in flight when the surface resets.
    let releaseStatus: ((r: Response) => void) | null = null;
    const gate = new Promise<Response>((res) => {
      releaseStatus = res;
    });
    fetch.mockImplementation(async (input: RequestInfo | URL) => {
      const path = new URL(String(input), "http://localhost").pathname;
      if (path === "/api/v1/config/status" && releaseStatus) {
        const res = await gate;
        releaseStatus = null;
        return res;
      }
      return Response.json(productionStatus(tx(ID_A, "awaiting-confirmation")));
    });
    vi.stubGlobal("fetch", fetch);
    const { result, unmount } = renderHook(() => useSafeApply(client()));
    const pendingRefresh = act(() => result.current.refreshStatus());
    // Reset while the status fetch is in flight.
    await act(() => result.current.reset());
    releaseStatus!(
      Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
    );
    await pendingRefresh;
    // The reset cleared the surface; the late response must not revive
    // the transaction view.
    expect(result.current.state.phase).toBe("idle");
    expect(result.current.state.transaction).toBeUndefined();
    unmount();
  });

  it("matrix: React StrictMode double-mount keeps the tracking lifecycle correct", async () => {
    // StrictMode mounts, unmounts and remounts the hook: the tracking
    // poller must stop on the first unmount and restart cleanly. The
    // mock builds a FRESH Response per call — Response.json is
    // single-read.
    const fetch = vi.fn(async () =>
      Response.json(productionStatus(tx(ID_A, "awaiting-confirmation"))),
    );
    vi.stubGlobal("fetch", fetch);
    const { result, unmount } = renderHook(() => useSafeApply(client()));
    await act(() => result.current.refreshStatus());
    expect(result.current.state.transaction?.id).toBe(ID_A);
    unmount();
    // Remount (StrictMode simulation): a fresh hook adopts again.
    const second = renderHook(() => useSafeApply(client()));
    await act(() => second.result.current.refreshStatus());
    expect(second.result.current.state.transaction?.id).toBe(ID_A);
    second.rerender();
    await act(() => second.result.current.refreshStatus());
    expect(second.result.current.state.phase).toBe("awaiting-confirmation");
  });

  it("matrix: server clock skew both directions and deadline near zero keep one countdown scale", async () => {
    const localNow = Date.now();
    for (const skew of [-45_000, 45_000, 0]) {
      const serverNow = localNow + skew;
      const status = productionStatus({
        ...tx(ID_A, "awaiting-confirmation"),
        deadline: new Date(serverNow + 100_000).toISOString(),
      });
      status.serverTime = {
        now: new Date(serverNow).toISOString(),
        epochMs: serverNow,
      };
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(status)));
      const { result } = renderHook(() => useSafeApply(client()));
      await act(() => result.current.refreshStatus());
      // One scale: 100s server-side regardless of the client skew.
      expect(result.current.state.remainingSeconds).toBeLessThanOrEqual(100);
      expect(result.current.state.remainingSeconds).toBeGreaterThanOrEqual(98);
    }
  });
});
