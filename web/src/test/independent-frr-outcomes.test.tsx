import { act, renderHook, waitFor } from "@testing-library/react";
import { expect, it, vi, afterEach } from "vitest";
import { APIClient } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";
afterEach(() => vi.restoreAllMocks());
function setup() {
  let doc: Record<string, unknown> = {
    transaction: {
      wired: true,
      pending: true,
      pendingID: "A",
      pendingPhase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 180000).toISOString(),
      currentID: "before",
    },
  };
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.spyOn(client, "fetch").mockImplementation(
    async () => ({ ok: true, data: doc, age: 0 }) as never,
  );
  vi.spyOn(client, "frrConfirm").mockResolvedValue({
    ok: true,
    data: { result: "confirmed" },
    age: 0,
  });
  const hook = renderHook(() => useFrrTransaction(client));
  return {
    ...hook,
    setDoc: (next: Record<string, unknown>) => {
      doc = next;
    },
  };
}
it("does not claim auto-rollback when another operator confirms the pending", async () => {
  const h = setup();
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  h.setDoc({
    transaction: {
      wired: true,
      pending: false,
      currentID: "candidate-confirmed-by-other-operator",
    },
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).not.toBe("expired");
});
it("shows current server recovery after the previous local confirmation", async () => {
  const h = setup();
  await waitFor(() =>
    expect(h.result.current.state.phase).toBe("awaiting-confirmation"),
  );
  await act(async () => {
    await h.result.current.confirm();
  });
  expect(h.result.current.state.phase).toBe("committed");
  h.setDoc({ transaction: { wired: true, recoveryRequired: true } });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.phase).toBe("recovery-required");
});
