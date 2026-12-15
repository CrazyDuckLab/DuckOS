import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { useSafeApply } from "../state/safeApply";

afterEach(() => vi.unstubAllGlobals());

const pending = {
  id: "11111111111111111111111111111111",
  phase: "awaiting-confirmation",
  deadline: new Date(Date.now() + 120_000).toISOString(),
  remainingMs: 120_000,
  supportedActions: ["confirm", "rollback"],
  baseRevision: "rev-1",
  candidate: { id: "rev-2" },
};
const client = () =>
  new APIClient({ token: "fixture", locale: "en", onFetch: () => {} });

it("reads pending from the production config status payload", async () => {
  const fetch = vi.fn().mockResolvedValue(
    Response.json({
      version: 2,
      current: { id: "rev-1" },
      pending,
    }),
  );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(() => result.current.refreshStatus());
  expect(fetch).toHaveBeenCalledWith(
    "/api/v1/config/status",
    expect.anything(),
  );
  expect(result.current.state.phase).toBe("awaiting-confirmation");
});

it("uses the id from the production config apply payload for Confirm", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ changes: [], issues: [], blastRadius: [] }),
    )
    .mockResolvedValueOnce(Response.json(pending, { status: 202 }))
    .mockResolvedValueOnce(
      Response.json({ id: pending.id, phase: "committed" }),
    );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await act(async () => {
    await result.current.confirm();
  });
  expect(fetch).toHaveBeenNthCalledWith(
    3,
    "/api/v1/config/confirm/" + pending.id,
    expect.anything(),
  );
});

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

it("rolls back through the production rollback URL keyed to the same id", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ changes: [], issues: [], blastRadius: [] }),
    )
    .mockResolvedValueOnce(Response.json(pending, { status: 202 }))
    .mockResolvedValueOnce(
      Response.json({
        transactionId: pending.id,
        phase: "rolled-back",
        receipt: {
          transactionId: pending.id,
          baseRevision: "rev-1",
          newRevision: "rev-1",
          completedAt: new Date().toISOString(),
          outcome: "rolled-back",
        },
      }),
    );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await act(async () => {
    await result.current.rollback("operator changed mind");
  });
  expect(fetch).toHaveBeenNthCalledWith(
    3,
    "/api/v1/config/rollback/" + pending.id,
    expect.anything(),
  );
  expect(result.current.state.phase).toBe("rolled-back");
});

it("surfaces a preflight refusal terminal released by the journal, not by the transport", async () => {
  // The agent refused before effects; the durable receipt lands in the
  // journal while the browser was gone. refreshStatus must release the
  // mirrored transaction only on the SAME-id outcome row.
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(productionStatus(pending)))
    .mockResolvedValueOnce(
      Response.json(
        productionStatus(null, [
          {
            transactionId: pending.id,
            before: "rev-1",
            candidate: "rev-2",
            result: "rolled-back",
            completedAt: new Date().toISOString(),
          },
        ]),
      ),
    );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.phase).toBe("rolled-back");
  expect(result.current.state.transaction).toBeUndefined();
});

it("does not fake awaiting-confirmation while the server phase is applying", async () => {
  const applying = {
    ...pending,
    phase: "applying",
    deadline: "",
    remainingMs: 0,
    supportedActions: [],
  };
  const fetch = vi
    .fn()
    .mockResolvedValue(Response.json(productionStatus(applying)));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.phase).toBe("applying");
  expect(result.current.state.transaction?.id).toBe(pending.id);
  expect(result.current.state.deadline).toBeNull();
});

it("keeps the last proven phase on connection loss and never treats a stopped countdown as rollback", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(productionStatus(pending)))
    .mockRejectedValueOnce(new TypeError("fetch failed"))
    // A status WITHOUT the pending and WITHOUT an outcome row for the
    // transaction (bounded retention / restart): absence proves nothing.
    .mockResolvedValueOnce(Response.json(productionStatus(null, [])));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  await act(async () => {
    await result.current.refreshStatus();
  });
  // No pending + no outcome: the last proven phase survives verbatim.
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  expect(result.current.state.transaction?.id).toBe(pending.id);
});

it("adopts the server phase and supported actions for a transaction this client did not start", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(Response.json(productionStatus(pending)));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.refreshStatus();
  });
  expect(result.current.state.transaction?.supportedActions).toEqual([
    "confirm",
    "rollback",
  ]);
  expect(result.current.state.transaction?.baseRevision).toBe("rev-1");
  expect(result.current.state.clockOffsetMs).toBeLessThanOrEqual(1000);
});

it("uses the same-ID durable outcome when a new pending is already present", async () => {
  const successor = { ...pending, id: "22222222222222222222222222222222" };
  const completed = {
    transactionId: pending.id,
    before: "rev-1",
    candidate: "rev-2",
    result: "rolled-back",
    completedAt: new Date().toISOString(),
  };
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(productionStatus(pending)))
    .mockResolvedValueOnce(
      Response.json(productionStatus(successor, [completed])),
    );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(() => result.current.refreshStatus());
  await act(() => result.current.refreshStatus());
  const state = result.current.state;
  expect(
    state.transaction?.id === pending.id &&
      state.phase === "awaiting-confirmation",
  ).toBe(false);
});

it("uses the server clock offset only once in the countdown", async () => {
  const localNow = Date.now();
  const serverNow = localNow - 45_000;
  const status = productionStatus({
    ...pending,
    deadline: new Date(serverNow + 120_000).toISOString(),
  });
  status.serverTime = {
    now: new Date(serverNow).toISOString(),
    epochMs: serverNow,
  };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json(status)));
  const { result } = renderHook(() => useSafeApply(client()));
  await act(() => result.current.refreshStatus());
  expect(result.current.state.remainingSeconds).toBeLessThanOrEqual(120);
  expect(result.current.state.remainingSeconds).toBeGreaterThanOrEqual(118);
});

// ---------------------------------------------------------------------------
// §1.3 production contract additions (reaccept-0bfc5f7): server-allowed
// actions, factual phases on refusals, same-ID receipts, stale payloads.

function applyAdmitted(fetch: ReturnType<typeof vi.fn>, tx = pending): void {
  fetch.mockResolvedValueOnce(
    Response.json({ changes: [], issues: [], blastRadius: [] }),
  );
  fetch.mockResolvedValueOnce(
    Response.json(
      { ...tx, phase: "applying", supportedActions: [] },
      { status: 202 },
    ),
  );
}

it("keeps the factual server phase when a rollback is refused", async () => {
  const fetch = vi.fn();
  applyAdmitted(fetch);
  fetch.mockResolvedValueOnce(Response.json(productionStatus(pending)));
  fetch.mockResolvedValueOnce(
    Response.json(
      { error: { code: "network_admission_unresolved" } },
      { status: 409 },
    ),
  );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  // Polling picked up the durable awaiting-confirmation verdict.
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  await act(async () => {
    await result.current.rollback("operator changed mind");
  });
  // Refused: the editor keeps the FACTUAL phase, no fake rolled-back.
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  expect(result.current.state.error?.stage).toBe("rolling-back");
});

it("confirms only through a receipt bound to the same transaction id", async () => {
  const other = { ...pending, id: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" };
  const fetch = vi.fn();
  applyAdmitted(fetch);
  fetch.mockResolvedValueOnce(Response.json(productionStatus(pending)));
  // The backend answers committed — but for a DIFFERENT transaction.
  fetch.mockResolvedValueOnce(
    Response.json({
      transactionId: other.id,
      phase: "committed",
      receipt: {
        transactionId: other.id,
        baseRevision: "rev-1",
        newRevision: "rev-9",
        completedAt: new Date().toISOString(),
        outcome: "committed",
      },
    }),
  );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await act(() => result.current.refreshStatus());
  await act(async () => {
    await result.current.confirm();
  });
  // Someone else's receipt must not commit OUR view.
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  expect(result.current.state.transaction?.id).toBe(pending.id);
});

it("does not revive a finished transaction from a stale status payload", async () => {
  const fetch = vi.fn();
  applyAdmitted(fetch);
  // Terminal observed through the journal (the immediate post-admission
  // poll picks it up asynchronously).
  fetch.mockResolvedValueOnce(
    Response.json(
      productionStatus(null, [
        {
          transactionId: pending.id,
          before: "rev-1",
          candidate: "rev-2",
          result: "committed",
          completedAt: new Date().toISOString(),
        },
      ]),
    ),
  );
  // A STALE payload still carrying the old pending must not bring it
  // back as active.
  fetch.mockResolvedValueOnce(Response.json(productionStatus(pending)));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await waitFor(() => expect(result.current.state.phase).toBe("applied"));
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("applied");
  expect(result.current.state.transaction).toBeUndefined();
});

it("stops polling after the terminal receipt for the tracked id", async () => {
  const fetch = vi.fn();
  applyAdmitted(fetch);
  fetch.mockResolvedValueOnce(
    Response.json(
      productionStatus(null, [
        {
          transactionId: pending.id,
          before: "rev-1",
          candidate: "rev-2",
          result: "committed",
          completedAt: new Date().toISOString(),
        },
      ]),
    ),
  );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  const readsAfterAdmission = fetch.mock.calls.length;
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("applied");
  // Further explicit refreshes still answer (read-only), but the tracked
  // transaction view stays cleared — the tracking goal is reached.
  await act(() => result.current.refreshStatus());
  expect(result.current.state.transaction).toBeUndefined();
  expect(fetch.mock.calls.length).toBeGreaterThan(readsAfterAdmission);
});

it("surfaces a communication failure while keeping the proven phase", async () => {
  const fetch = vi.fn();
  applyAdmitted(fetch);
  fetch.mockResolvedValueOnce(Response.json(productionStatus(pending)));
  fetch.mockRejectedValueOnce(new TypeError("fetch failed"));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("awaiting-confirmation");
  expect(result.current.state.connectionError).toBeTruthy();
});

it("polls Status immediately after an admission-phase apply response", async () => {
  const fetch = vi.fn();
  applyAdmitted(fetch); // apply answers 202 with phase "applying"
  fetch.mockResolvedValueOnce(Response.json(productionStatus(pending)));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  // The hook must have already polled Status right after admission:
  // the third fetch is the status read.
  expect(fetch.mock.calls[2]?.[0]).toBe("/api/v1/config/status");
  expect(result.current.state.phase).toBe("awaiting-confirmation");
});

it("surfaces the apply error on the error stage after a refused apply", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      Response.json({ changes: [], issues: [], blastRadius: [] }),
    )
    .mockResolvedValueOnce(
      Response.json({ error: { code: "revision_conflict" } }, { status: 409 }),
    );
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  expect(result.current.state.phase).toBe("failed");
  expect(result.current.state.error?.stage).toBe("applying");
  expect(result.current.state.error?.message).toBeTruthy();
});

it("recovers the admitted transaction when the apply response is lost", async () => {
  // Production-compatible mocks: the apply body carries the client's
  // requestId and the status payload echoes it as the transaction id —
  // exactly what the backend stores and returns.
  let sentRequestId = "";
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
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
      sentRequestId = body.requestId ?? "";
      throw new TypeError("Failed to fetch"); // lost 202
    }
    if (path === "/api/v1/config/status") {
      return Response.json(
        productionStatus({
          ...pending,
          id: sentRequestId,
          requestId: sentRequestId,
        }),
      );
    }
    return Response.json({});
  });
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  // The surface never claims failure; the watching banner stays until
  // the transaction reaches a terminal.
  expect(result.current.state.error?.message).toContain("response lost");
  expect(result.current.state.phase).not.toBe("failed");
  // The tracking poll adopts the pending bound to the SENT requestId.
  await waitFor(() =>
    expect(result.current.state.phase).toBe("awaiting-confirmation"),
  );
  expect(result.current.state.transaction?.id).toBe(sentRequestId);
});

it("does not present an unrelated pending as the locally submitted Apply after a transport failure", async () => {
  // Production-compatible mocks: the unrelated pending belongs to a
  // DIFFERENT request — its id and requestId never match the one this
  // client sent, so the poller must not adopt it into the local card.
  let sentRequestId = "";
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = new URL(String(input), "http://localhost").pathname;
    if (path === "/api/v1/config/diff") {
      return Response.json({
        baseRevision: "reviewed-base",
        diffDigest: "d",
        findings: [],
      });
    }
    if (path === "/api/v1/config/apply") {
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        requestId?: string;
      };
      sentRequestId = body.requestId ?? "";
      throw new TypeError("Failed to fetch"); // lost 202
    }
    if (path === "/api/v1/config/status") {
      return Response.json(
        productionStatus({
          ...pending,
          id: "99999999999999999999999999999999",
          requestId: "88888888888888888888888888888888",
        }),
      );
    }
    return Response.json({});
  });
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(async () => {
    await result.current.diffAndApply({});
  });
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
  expect(result.current.state.transaction?.id).not.toBe(
    "99999999999999999999999999999999",
  );
  expect(result.current.state.transaction?.id).not.toBe(sentRequestId);
  expect(result.current.state.phase).not.toBe("awaiting-confirmation");
  // The unrelated pending stays visible on the reopen surface.
  expect((result.current.state.status?.pending as { id?: string })?.id).toBe(
    "99999999999999999999999999999999",
  );
});

it("does not attach a successor countdown to a completed transaction", async () => {
  const next = { ...pending, id: "22222222222222222222222222222222" };
  const outcome = { transactionId: pending.id, result: "rolled-back" };
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json(productionStatus(pending)))
    .mockResolvedValueOnce(Response.json(productionStatus(next, [outcome])));
  vi.stubGlobal("fetch", fetch);
  const { result } = renderHook(() => useSafeApply(client()));
  await act(() => result.current.refreshStatus());
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("rolled-back");
  expect(result.current.state.transaction).toBeUndefined();
  expect(result.current.state.deadline).toBeNull();
  expect(result.current.state.remainingSeconds).toBeNull();
});

it("clears the active confirmation clock when the same pending enters recovery", async () => {
  const recovery = {
    ...pending,
    phase: "recovery-required",
    deadline: "",
    supportedActions: [],
  };
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValueOnce(Response.json(productionStatus(pending)))
      .mockResolvedValueOnce(Response.json(productionStatus(recovery))),
  );
  const { result } = renderHook(() => useSafeApply(client()));
  await act(() => result.current.refreshStatus());
  expect(result.current.state.deadline).not.toBeNull();
  await act(() => result.current.refreshStatus());
  expect(result.current.state.phase).toBe("recovery-required");
  expect(result.current.state.transaction?.id).toBe(pending.id);
  expect(result.current.state.deadline).toBeNull();
  expect(result.current.state.remainingSeconds).toBeNull();
});
