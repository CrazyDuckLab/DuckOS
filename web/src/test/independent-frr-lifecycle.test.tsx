import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";

afterEach(() => vi.restoreAllMocks());
function setup(phase = "awaiting-confirmation") {
  let doc = {
    transaction: {
      wired: true,
      pending: true,
      pendingID: "server-transaction-A",
      pendingPhase: phase,
      deadline: new Date(Date.now() + 180000).toISOString(),
    },
  };
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(
    async () => ({ ok: true, data: doc, age: 0 }) as never,
  );
  const hook = renderHook(() => useFrrTransaction(client));
  return {
    ...hook,
    setDoc: (next: typeof doc) => {
      doc = next;
    },
    getDoc: () => doc,
  };
}
it("clears the old countdown when a refreshed status no longer contains pending", async () => {
  const h = setup();
  await waitFor(() => expect(h.result.current.state.deadline).not.toBeNull());
  h.setDoc({
    transaction: {
      wired: true,
      pending: false,
      pendingID: "",
      pendingPhase: "",
      deadline: "",
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.deadline).toBeNull();
  expect(h.result.current.state.remainingSeconds).toBeNull();
});
it("shows recovery-required when the durable pending changes to recovery-required", async () => {
  const h = setup();
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: {
      ...h.getDoc().transaction,
      pendingPhase: "recovery-required",
      deadline: "",
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("recovery-required");
  expect(h.result.current.state.deadline).toBeNull();
});
it("awaits the server outcome when its deadline is past but it still reports pending", async () => {
  const h = setup();
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: {
      ...h.getDoc().transaction,
      deadline: new Date(Date.now() - 5000).toISOString(),
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).not.toBe("expired");
});
it("surfaces the actual backend recoveryRequired document as recovery", async () => {
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockResolvedValue({
    ok: true,
    data: { transaction: { wired: true, recoveryRequired: true } },
    age: 0,
  } as never);
  const h = renderHook(() => useFrrTransaction(client));
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("recovery-required");
});
