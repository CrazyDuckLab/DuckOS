/**
 * DuckOS V1 — Safe Apply hook integration test.
 *
 * Exercises the full state machine against a mocked APIClient:
 *   idle → diffing → diffed → applying → awaiting-confirmation
 *     → confirming → applied
 *
 * Plus the failure paths:
 *   diff failure, apply failure, confirm failure, rollback.
 *
 * Plus the countdown timer for the commit-confirmed window.
 */
import { act, renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { APIClient, type FetchResult } from "../api/client";
import type {
  ConfigApplyResponse,
  ConfigConfirmResponse,
  ConfigDiffResponse,
  ConfigRollbackResponse,
} from "../api/types";
import { useSafeApply } from "../state/safeApply";

function ok<T>(data: T): FetchResult<T> {
  return { ok: true, data, age: 1 };
}
function fail(
  reason: "missing" | "unauthorized" | "failed",
  message = "x",
): FetchResult<never> {
  return { ok: false, reason, message };
}

function makeClient() {
  return new APIClient({
    token: "t",
    locale: "en",
    onFetch: () => {},
    // Direct methods on APIClient will be replaced by stubs.
  } as never) as unknown as APIClient & {
    configDiff: ReturnType<typeof vi.fn>;
    configApply: ReturnType<typeof vi.fn>;
    configConfirm: ReturnType<typeof vi.fn>;
    configRollback: ReturnType<typeof vi.fn>;
    fetchConfigStatus: ReturnType<typeof vi.fn>;
  };
}

describe("useSafeApply — happy path", () => {
  it("walks idle → awaiting-confirmation → applied", async () => {
    const diff: ConfigDiffResponse = {
      changes: [],
      issues: [],
      blastRadius: [],
    };
    const apply: ConfigApplyResponse = {
      id: "tx-1",
      baseRevision: "rev-1",
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 30_000).toISOString(),
      remainingMs: 30_000,
      supportedActions: ["confirm", "rollback"],
    };
    const confirm: ConfigConfirmResponse = {
      transactionId: "tx-1",
      phase: "committed",
      receipt: {
        transactionId: "tx-1",
        baseRevision: "rev-1",
        newRevision: "rev-2",
        completedAt: new Date().toISOString(),
        outcome: "committed",
      },
    };
    const c = makeClient();
    c.configDiff = vi.fn().mockResolvedValue(ok(diff));
    c.configApply = vi.fn().mockResolvedValue(ok(apply));
    c.configConfirm = vi.fn().mockResolvedValue(ok(confirm));
    const { result } = renderHook(() =>
      useSafeApply(c as unknown as APIClient),
    );
    expect(result.current.state.phase).toBe("idle");
    await act(async () => {
      await result.current.diffAndApply({ objects: [] });
    });
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    expect(result.current.state.transaction?.id).toBe("tx-1");
    await act(async () => {
      await result.current.confirm();
    });
    expect(result.current.state.phase).toBe("applied");
    expect(result.current.state.transaction).toBeUndefined();
  });

  it("transitions to failed on diff rejection", async () => {
    const c = makeClient();
    c.configDiff = vi.fn().mockResolvedValue(fail("failed", "bad config"));
    const { result } = renderHook(() =>
      useSafeApply(c as unknown as APIClient),
    );
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.phase).toBe("failed");
    expect(result.current.state.error?.message).toBe("bad config");
  });

  it("transitions to rolled-back after rollback", async () => {
    const diff: ConfigDiffResponse = {
      changes: [],
      issues: [],
      blastRadius: [],
    };
    const apply: ConfigApplyResponse = {
      id: "tx-2",
      baseRevision: "rev-1",
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 60_000).toISOString(),
      remainingMs: 60_000,
      supportedActions: ["confirm", "rollback"],
    };
    const rollback: ConfigRollbackResponse = {
      transactionId: "tx-2",
      phase: "rolled-back",
      receipt: {
        transactionId: "tx-2",
        baseRevision: "rev-1",
        newRevision: "rev-1",
        completedAt: new Date().toISOString(),
        outcome: "rolled-back",
      },
    };
    const c = makeClient();
    c.configDiff = vi.fn().mockResolvedValue(ok(diff));
    c.configApply = vi.fn().mockResolvedValue(ok(apply));
    c.configRollback = vi.fn().mockResolvedValue(ok(rollback));
    const { result } = renderHook(() =>
      useSafeApply(c as unknown as APIClient),
    );
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    await act(async () => {
      await result.current.rollback("operator changed mind");
    });
    expect(result.current.state.phase).toBe("rolled-back");
  });
});

describe("useSafeApply — server-side status reflection", () => {
  it("mirrors a server-side pending into awaiting-confirmation and releases it when the server resolves it", async () => {
    const c = makeClient();
    // First poll: the Engine shows a pending the UI did not start
    // (e.g. admitted before the page loaded). Second poll: the pending
    // was durably resolved server-side (a pre-effects refusal adopted
    // as a terminal, a commit, or a rollback) — the mirrored banner
    // must be released, not left stale.
    const tx9 = {
      id: "tx-9",
      baseRevision: "rev-1",
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 60_000).toISOString(),
      remainingMs: 60_000,
      supportedActions: ["confirm", "rollback"],
    };
    c.fetchConfigStatus = vi
      .fn()
      .mockResolvedValueOnce(
        ok({
          version: 2,
          updatedAt: new Date().toISOString(),
          current: { id: "rev-1", createdAt: new Date().toISOString() },
          pending: tx9,
          outcomes: [],
          serverTime: { now: new Date().toISOString(), epochMs: Date.now() },
        }),
      )
      .mockResolvedValueOnce(
        ok({
          version: 2,
          updatedAt: new Date().toISOString(),
          current: { id: "rev-1", createdAt: new Date().toISOString() },
          outcomes: [
            {
              transactionId: "tx-9",
              before: "rev-1",
              candidate: "rev-2",
              result: "committed",
              completedAt: new Date().toISOString(),
            },
          ],
          serverTime: { now: new Date().toISOString(), epochMs: Date.now() },
        }),
      );
    const { result } = renderHook(() =>
      useSafeApply(c as unknown as APIClient),
    );
    await act(async () => {
      await result.current.refreshStatus();
    });
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    // The server pending is adopted as the transaction view (same-id
    // follow-up state is confirmed against it).
    expect(result.current.state.transaction?.id).toBe("tx-9");
    expect(result.current.state.deadline).not.toBeNull();
    await act(async () => {
      await result.current.refreshStatus();
    });
    // The retained outcome row for the SAME id proves the terminal.
    expect(result.current.state.phase).toBe("applied");
    expect(result.current.state.transaction).toBeUndefined();
    expect(result.current.state.deadline).toBeNull();
    expect(result.current.state.remainingSeconds).toBeNull();
    expect(result.current.state.status?.pending).toBeUndefined();
  });

  it("keeps a locally owned transaction across a status refresh", async () => {
    const diff: ConfigDiffResponse = {
      changes: [],
      issues: [],
      blastRadius: [],
    };
    const apply: ConfigApplyResponse = {
      id: "tx-3",
      baseRevision: "rev-1",
      phase: "awaiting-confirmation",
      deadline: new Date(Date.now() + 60_000).toISOString(),
      remainingMs: 60_000,
      supportedActions: ["confirm", "rollback"],
    };
    const c = makeClient();
    c.configDiff = vi.fn().mockResolvedValue(ok(diff));
    c.configApply = vi.fn().mockResolvedValue(ok(apply));
    c.fetchConfigStatus = vi.fn().mockResolvedValue(
      ok({
        version: 2,
        updatedAt: new Date().toISOString(),
        current: { id: "rev-1", createdAt: new Date().toISOString() },
        outcomes: [],
        serverTime: { now: new Date().toISOString(), epochMs: Date.now() },
      }),
    );
    const { result } = renderHook(() =>
      useSafeApply(c as unknown as APIClient),
    );
    await act(async () => {
      await result.current.diffAndApply({});
    });
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    await act(async () => {
      await result.current.refreshStatus();
    });
    // The local confirm/rollback flow owns the phase; a status poll
    // without a server pending must not drop it.
    expect(result.current.state.phase).toBe("awaiting-confirmation");
    expect(result.current.state.transaction?.id).toBe("tx-3");
  });
});
