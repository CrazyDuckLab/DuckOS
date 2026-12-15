import { act, renderHook } from "@testing-library/react";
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
