import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";
afterEach(() => vi.restoreAllMocks());
function doc(id: string) {
  return {
    transaction: {
      wired: true,
      pending: true,
      pendingID: id,
      pendingPhase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 180000).toISOString(),
    },
  };
}
it("keeps the newer server pending when an older overlapping status request arrives last", async () => {
  const client = new APIClient({ token: "fixture", locale: "en" });
  const result = (data: unknown) => ({ ok: true, data, age: 0 }) as never;
  let completeOld!: (value: never) => void;
  vi.spyOn(client, "fetch")
    .mockResolvedValueOnce(result(doc("A")))
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          completeOld = resolve;
        }),
    )
    .mockResolvedValueOnce(result(doc("B")));
  const h = renderHook(() => useFrrTransaction(client));
  await waitFor(() => expect(h.result.current.state.id).toBe("A"));
  let old!: Promise<void>;
  await act(async () => {
    old = h.result.current.refresh();
  });
  await act(async () => {
    await h.result.current.refresh();
  });
  expect(h.result.current.state.id).toBe("B");
  await act(async () => {
    completeOld(result(doc("A")));
    await old;
  });
  expect(h.result.current.state.id).toBe("B");
});
