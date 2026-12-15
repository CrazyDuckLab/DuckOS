/**
 * DuckOS V1 — Safe Apply workflow hook.
 *
 * The UI flow mirrors the product contract:
 *
 *   diff    → POST /api/v1/config/diff        (validate + review)
 *   apply   → POST /api/v1/config/apply       (start transaction; 202 active
 *                                              or 200 sync terminal)
 *   confirm → POST /api/v1/config/confirm/{id} (commit, before deadline)
 *   rollback→ POST /api/v1/config/rollback/{id} (cancel, optional reason)
 *
 * Wire contract: every payload shape and adaptation lives in
 * api/configContract.ts (mirrors internal/engine/config.go). The hook
 * renders SERVER phases and SERVER-authorised actions; follow-up state
 * is confirmed only for the SAME transaction id this client admitted.
 *
 * Active-transaction tracking (reaccept-0bfc5f7): after an accepted
 * POST the hook refreshes immediately and then polls Status on a
 * bounded single-flight interval while the transaction is active.
 * Polling stops on unmount/close, after a terminal receipt for the
 * tracked id, and on reset. A late response for a superseded
 * generation is dropped; polls never run concurrently. When Status is
 * unreachable the hook keeps the last proven phase and surfaces the
 * connection error to the operator — a stopped countdown is never a
 * rollback, and terminals come only from receipts or journal outcome
 * rows bound to the same id.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import {
  applyTransactionView,
  outcomeFor,
  outcomePhase,
  pendingView,
  statusClock,
  type TransactionView,
} from "../api/configContract";
import type {
  ConfigApplyOutcome,
  ConfigDiffResponse,
  ConfigIntent,
  ConfigStatus,
} from "../api/types";

export type Phase =
  | "idle"
  | "diffing"
  | "diffed"
  | "applying"
  | "awaiting-confirmation"
  | "confirming"
  | "rolling-back"
  | "recovery-required"
  | "applied"
  | "rolled-back"
  | "failed";

/** Bounded Status poll interval while a transaction is active. */
const TRACK_INTERVAL_MS = 1000;

export interface SafeApplyState {
  phase: Phase;
  diff?: ConfigDiffResponse;
  transaction?: TransactionView;
  status?: ConfigStatus;
  error?: { stage: Phase; message: string; status?: number };
  /** Set while Status is unreachable during tracking; the phase stays. */
  connectionError?: string;
  /** Server clock offset (clientNow − serverEpochMs), from the last status. */
  clockOffsetMs: number;
  /** Epoch ms (server clock re-based) when confirm must complete, or null. */
  deadline: number | null;
  /** Seconds remaining to confirm. */
  remainingSeconds: number | null;
}

export interface SafeApplyApi {
  state: SafeApplyState;
  /** Run diff → apply, returning the diff so the operator can review. */
  diffAndApply(
    intent: ConfigIntent,
    options?: { windowSeconds?: number; note?: string },
  ): Promise<FetchResult<ConfigDiffResponse>>;
  confirm(): Promise<FetchResult<unknown>>;
  rollback(reason?: string): Promise<FetchResult<unknown>>;
  reset(): void;
  /** Refresh the live pending status from /api/v1/config/status. */
  refreshStatus(): Promise<void>;
}

/** A fresh 16-byte hex request identity (state.ValidTransactionID shape). */
function newRequestId(): string {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes)
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

/** Server phases the UI phase union maps onto directly. */
function phaseFromServer(server: string): Phase | null {
  switch (server) {
    case "prepared":
    case "applying":
      return "applying";
    case "awaiting-confirmation":
      return "awaiting-confirmation";
    case "rolling-back":
      return "rolling-back";
    case "recovery-required":
      return "recovery-required";
    case "committed":
      return "applied";
    case "rolled-back":
      return "rolled-back";
  }
  return null;
}

export function useSafeApply(client: APIClient): SafeApplyApi {
  const [state, setState] = useState<SafeApplyState>({
    phase: "idle",
    clockOffsetMs: 0,
    deadline: null,
    remainingSeconds: null,
  });
  const timer = useRef<number | null>(null);
  // Active-transaction tracking: one bounded single-flight poller.
  const track = useRef<{
    generation: number;
    timer: number | null;
    inFlight: boolean;
    txId: string | null;
    // The request identity this surface submitted (client-generated
    // requestId, echoed by the backend as the transaction id) and the
    // base revision the apply was submitted against — the correlation
    // keys for a lost apply response.
    requestId: string | null;
    expectedBase: string | undefined;
  }>({
    generation: 0,
    timer: null,
    inFlight: false,
    txId: null,
    requestId: null,
    expectedBase: undefined,
  });
  // The id of the transaction this surface last saw reach a durable
  // terminal. A stale Status payload that still carries its pending
  // must never revive it (reaccept-0bfc5f7 §1.3).
  const lastTerminalId = useRef<string | null>(null);
  // Mirror of state.transaction?.id — the journal-outcome scan uses it
  // for adopted (reopen) transactions that are not request-tracked.
  const txIdMirror = useRef<string | null>(null);
  // Freshness gate: Status payloads older than the last processed one
  // (a late response after a newer poll) are dropped — the card must
  // not flip-flop between server transactions on stale deliveries.
  const lastStatusUpdated = useRef<string | null>(null);

  const clearTimer = useCallback(() => {
    if (timer.current !== null) {
      window.clearInterval(timer.current);
      timer.current = null;
    }
  }, []);

  /** Stop the Status poller and invalidate in-flight responses. */
  const stopTracking = useCallback(() => {
    track.current.generation += 1;
    track.current.txId = null;
    track.current.requestId = null;
    track.current.expectedBase = undefined;
    if (track.current.timer !== null) {
      window.clearInterval(track.current.timer);
      track.current.timer = null;
    }
    track.current.inFlight = false;
  }, []);

  const tick = useCallback(() => {
    setState((s) => {
      if (!s.deadline) return s;
      // The adapter already re-based the server deadline onto the local
      // timeline (configContract.deadlineEpochMs); the offset is applied
      // EXACTLY ONCE — there.
      const remainingMs = s.deadline - Date.now();
      const remainingSeconds = Math.max(0, Math.floor(remainingMs / 1000));
      if (remainingSeconds === s.remainingSeconds) return s;
      // The countdown reaching zero only stops the countdown: the
      // server may still confirm, roll back, or be unreachable. The
      // phase moves only on server evidence.
      return { ...s, remainingSeconds };
    });
  }, []);

  const startCountdown = useCallback(
    (deadline: number) => {
      clearTimer();
      setState((s) => ({ ...s, deadline }));
      tick();
      timer.current = window.setInterval(tick, 1000);
    },
    [clearTimer, tick],
  );

  // Unmount: stop both the countdown and the Status poller.
  useEffect(
    () => () => {
      if (timer.current !== null) window.clearInterval(timer.current);
      if (track.current.timer !== null)
        window.clearInterval(track.current.timer);
    },
    [],
  );

  /**
   * Pull /api/v1/config/status and reconcile it with the tracked
   * transaction. Never invents a phase: everything below is keyed to
   * explicit server evidence (a pending with an id, or a durable
   * outcome row bound to the tracked id — which wins even when a
   * successor pending already exists in the same payload). A late
   * response for a superseded generation is dropped.
   */
  const refreshStatus = useCallback(async () => {
    const generation = track.current.generation;
    if (track.current.inFlight) return; // no concurrent polls
    track.current.inFlight = true;
    let r: FetchResult<ConfigStatus>;
    try {
      r = await client.fetchConfigStatus();
    } finally {
      track.current.inFlight = false;
    }
    if (generation !== track.current.generation) {
      return; // stale generation: a newer transaction superseded this poll
    }
    if (!r.ok) {
      // Lost connection or unavailable journal: keep the last proven
      // phase untouched, but let the operator SEE the communication
      // failure.
      setState((s) => ({
        ...s,
        connectionError: r.message || "Status is unreachable",
      }));
      return;
    }
    const payload = r.data;
    // Stale-payload gate: a response older than the last processed one
    // (a late delivery after a newer poll) is dropped wholesale — the
    // card must not flip back to a transaction the server already
    // replaced.
    if (
      lastStatusUpdated.current !== null &&
      payload.updatedAt < lastStatusUpdated.current
    ) {
      return;
    }
    lastStatusUpdated.current = payload.updatedAt;
    const offset = statusClock(payload);
    const serverPending = pendingView(payload.pending, offset);
    // Terminal scan: a durable outcome for the REQUEST-TRACKED id or
    // for the locally adopted transaction is terminal for this surface.
    const scanId = track.current.txId ?? txIdMirror.current;
    const scanOutcome = scanId
      ? outcomeFor(payload.outcomes, scanId)
      : undefined;
    const scanTerminal = scanOutcome
      ? outcomePhase({ phase: scanOutcome.result } as ConfigApplyOutcome)
      : null;
    // Branch decision computed BEFORE the updater: React defers updater
    // execution, so every consequence (stopTracking, countdown start,
    // lastTerminalId) must be derived from refs and the payload — never
    // from flags mutated inside the updater.
    const follow =
      serverPending != null && txIdMirror.current === serverPending.id;
    const trackedKnown = track.current.txId !== null && !follow;
    const idMatch =
      serverPending != null &&
      (serverPending.id === track.current.txId ||
        serverPending.requestId === track.current.txId);
    // Strict correlation: a pending that carries neither our request id
    // nor our transaction id is not this apply's admission. There is no
    // base-only fallback.
    const adoptKnown = trackedKnown && idMatch;
    const adoptReopen =
      serverPending != null &&
      !follow &&
      !trackedKnown &&
      serverPending.id !== lastTerminalId.current;
    // The phase this poll lands on (server truth in every adopting or
    // following branch) — the countdown binds only to
    // awaiting-confirmation.
    const nextPhase = serverPending
      ? phaseFromServer(serverPending.phase)
      : null;
    const nextPhaseIsAwaiting = nextPhase === "awaiting-confirmation";
    if (scanTerminal) {
      // The terminal consequence MUST run before setState: React defers
      // updater execution to the next render, so a flag mutated inside
      // the updater is invisible to the code below.
      lastTerminalId.current = scanId;
      stopTracking();
    }
    setState((s) => {
      const next: SafeApplyState = {
        ...s,
        status: payload,
        clockOffsetMs: offset,
        connectionError: undefined,
      };
      if (scanTerminal) {
        // The same-id durable receipt wins over anything else in the
        // payload — including a successor pending: deadline and actions
        // of B must never decorate A's view, and a stale payload must
        // never revive a finished transaction. The watching banner (if
        // any) resolves with the receipt.
        next.phase = scanTerminal === "committed" ? "applied" : "rolled-back";
        next.transaction = undefined;
        next.deadline = null;
        next.remainingSeconds = null;
        next.error = undefined;
        txIdMirror.current = null;
        return next;
      }
      if (serverPending) {
        if (follow) {
          // Same id: the server's phase is the proven state for OUR
          // transaction — follow it (including applying/rolling-back).
          if (nextPhase) next.phase = nextPhase;
          next.transaction = serverPending;
          // Uniform phase-exit: any authoritative move of THIS pending
          // out of awaiting-confirmation (recovery-required, rolling
          // back, back to applying) ends the confirmation clock — the
          // old deadline must not survive the phase it belonged to.
          if (next.phase !== "awaiting-confirmation") {
            next.deadline = null;
            next.remainingSeconds = null;
            clearTimer();
          }
        } else if (trackedKnown && !adoptKnown) {
          // Tracking a KNOWN request id (client-generated requestId,
          // echoed by the backend as the transaction id) and the
          // visible pending is NOT bound to it: another operator's or
          // another surface's transaction. It stays in the status
          // payload (reopen surface) and never claims the local Apply
          // flow — keep the watching phase.
        } else if (adoptKnown) {
          // The pending bound to THIS request: adopt it into the local
          // card. The "response lost" watching banner stays until the
          // transaction reaches a terminal — it is the record of HOW
          // this surface recovered its admission.
          if (nextPhase) next.phase = nextPhase;
          next.transaction = serverPending;
          txIdMirror.current = serverPending.id;
          if (next.phase !== "awaiting-confirmation") {
            next.deadline = null;
            next.remainingSeconds = null;
            clearTimer();
          }
        } else if (adoptReopen) {
          // Fresh surface (or a surface carrying a different pending):
          // adopt the server pending so a reopened surface shows the
          // real transaction. A surface that just finished its own
          // transaction never revives that same id from a stale
          // payload.
          next.transaction = serverPending;
          txIdMirror.current = serverPending.id;
          if (nextPhase) next.phase = nextPhase;
          if (next.phase !== "awaiting-confirmation") {
            next.deadline = null;
            next.remainingSeconds = null;
            clearTimer();
          }
        }
        // Deadline and actions come from the SAME adopted/followed
        // transaction the phase belongs to — never from a successor.
        if (
          (follow || adoptKnown || adoptReopen) &&
          serverPending.deadlineEpochMs != null &&
          next.phase === "awaiting-confirmation"
        ) {
          next.deadline = serverPending.deadlineEpochMs;
        }
      } else if (s.transaction) {
        // No server pending and no outcome row for the scanned id
        // (handled above): bounded retention means absence proves
        // nothing — keep the last proven phase.
      }
      return next;
    });
    // The countdown binds ONLY to a transaction this surface adopted or
    // follows, in the awaiting-confirmation phase. A successor pending
    // after a terminal never re-arms the cleared card's timer, the
    // terminal clears the timer itself, and a phase exit from awaiting
    // (recovery-required, rolling back) does not re-arm it either.
    const pendingDeadline =
      serverPending != null &&
      (follow || adoptKnown || adoptReopen) &&
      !scanTerminal &&
      nextPhaseIsAwaiting &&
      txIdMirror.current === serverPending.id
        ? serverPending.deadlineEpochMs
        : null;
    if (pendingDeadline != null) startCountdown(pendingDeadline);
  }, [client, clearTimer, startCountdown, stopTracking]);

  /**
   * Bounded single-flight Status polling while a transaction is active.
   * An admission-phase response (prepared/applying) carries no verdict,
   * so the first poll fires immediately; an awaiting-confirmation
   * response already IS the server verdict (deadline + actions) and the
   * interval picks up the terminal without an extra initial fetch.
   */
  const beginTracking = useCallback(
    (txId: string | null, immediate: boolean) => {
      track.current.generation += 1;
      track.current.txId = txId;
      track.current.requestId = txId;
      if (track.current.timer !== null) {
        window.clearInterval(track.current.timer);
      }
      if (immediate) {
        void refreshStatus();
      }
      track.current.timer = window.setInterval(() => {
        void refreshStatus();
      }, TRACK_INTERVAL_MS);
    },
    [refreshStatus],
  );

  const diffAndApply = useCallback(
    async (
      intent: ConfigIntent,
      options?: { windowSeconds?: number; note?: string },
    ): Promise<FetchResult<ConfigDiffResponse>> => {
      void options?.note;
      setState((s) => ({
        ...s,
        phase: "diffing",
        error: undefined,
        connectionError: undefined,
      }));
      const d = await client.configDiff(intent);
      if (!d.ok) {
        setState((s) => ({
          ...s,
          phase: "failed",
          error: { stage: "diffing", message: d.message, status: d.status },
        }));
        return d;
      }
      setState((s) => ({ ...s, phase: "diffed", diff: d.data }));

      setState((s) => ({ ...s, phase: "applying" }));
      // The request identity is created HERE, before the POST: the
      // backend stores it as the transaction id, so a lost response
      // leaves a correlatable admission on the journal instead of an
      // unattributable one.
      const submittedRequestId = newRequestId();
      const submittedBase = d.data.baseRevision || undefined;
      const a = await client.configApply(intent, {
        // The engine's optimistic precondition: apply against the exact
        // revision the diff was computed from.
        expected: submittedBase,
        windowSeconds: options?.windowSeconds,
        // The revision journal mandates a non-empty reason.
        reason: options?.note || "operator apply from the web interface",
        requestId: submittedRequestId,
      });
      if (!a.ok) {
        if (a.reason === "network") {
          // LOST APPLY RESPONSE (reaccept-0bfc5f7 §3 witness, installed
          // run on duck-lab-a): the transport died without an HTTP
          // verdict, so the admission is UNKNOWN — the backend may have
          // accepted the transaction before the connection dropped. Do
          // not claim a failure: keep the applying phase, surface the
          // loss, and track the journal. The poller adopts the admitted
          // pending (no local transaction → adopt branch) and the flow
          // converges to Confirm; an empty journal keeps the watching
          // banner honest for an operator retry.
          setState((s) => ({
            ...s,
            phase: "applying",
            error: {
              stage: "applying",
              message:
                "Apply response lost; watching the journal for the admitted transaction.",
            },
          }));
          // Track by the request identity sent in the body: the backend
          // stores it as the transaction id, so the poller correlates
          // the admitted pending (or its outcome) by ID — never an
          // unrelated pending. The immediate poll recovers the admission
          // within milliseconds; the interval keeps watching while the
          // banner is up.
          track.current.expectedBase = submittedBase;
          beginTracking(submittedRequestId, true);
          return d;
        }
        setState((s) => ({
          ...s,
          phase: "failed",
          error: { stage: "applying", message: a.message, status: a.status },
        }));
        return d;
      }
      const view = applyTransactionView(a.data, 0);
      const terminal = outcomePhase({
        phase: view.phase,
      } as ConfigApplyOutcome);
      if (terminal === "committed" || terminal === "rolled-back") {
        // Synchronous terminal (HTTP 200): the transaction never opened
        // a confirmation window.
        stopTracking();
        lastTerminalId.current = view.id;
        void refreshStatus();
        setState((s) => ({
          ...s,
          phase: terminal === "committed" ? "applied" : "rolled-back",
          transaction: view,
          deadline: null,
          remainingSeconds: null,
        }));
        return d;
      }
      const mapped = phaseFromServer(view.phase) ?? "applying";
      setState((s) => ({
        ...s,
        phase: mapped,
        transaction: view,
        deadline: view.deadlineEpochMs,
        remainingSeconds:
          view.remainingMs !== null
            ? Math.max(0, Math.floor(view.remainingMs / 1000))
            : null,
      }));
      if (view.deadlineEpochMs && mapped === "awaiting-confirmation") {
        startCountdown(view.deadlineEpochMs);
      }
      // The admission phase is not the durable verdict: track the
      // transaction by its admitted id (the client requestId when the
      // backend adopted it) — immediate first poll for admission
      // phases, then a bounded single-flight interval — until a
      // terminal receipt lands.
      beginTracking(view.id, mapped === "applying");
      return d;
    },
    [client, startCountdown, beginTracking, stopTracking, refreshStatus],
  );

  const confirm = useCallback(async (): Promise<FetchResult<unknown>> => {
    const tx = state.transaction;
    if (!tx) {
      setState((s) => ({
        ...s,
        phase: "failed",
        error: {
          stage: "confirming",
          message: "No active transaction to confirm.",
        },
      }));
      return { ok: false, reason: "failed", message: "No active transaction." };
    }
    setState((s) => ({ ...s, phase: "confirming" }));
    clearTimer();
    const r = await client.configConfirm(tx.id);
    if (!r.ok) {
      // Refused confirm: surface the error but keep the transaction —
      // the server phase still rules.
      setState((s) => ({
        ...s,
        phase: s.transaction
          ? (phaseFromServer(s.transaction.phase) ?? s.phase)
          : "failed",
        error: { stage: "confirming", message: r.message, status: r.status },
      }));
      return r;
    }
    // The receipt must belong to the SAME transaction id this client
    // confirmed — a committed verdict for another id proves nothing
    // about ours.
    const terminal =
      r.data && r.data.transactionId === tx.id ? outcomePhase(r.data) : null;
    if (terminal === "committed") {
      stopTracking();
      lastTerminalId.current = tx.id;
      setState((s) => ({
        ...s,
        phase: "applied",
        transaction: undefined,
        deadline: null,
        remainingSeconds: null,
      }));
      // Refresh the stored status so reopen banners stop rendering the
      // committed transaction from the stale snapshot.
      void refreshStatus();
      return r;
    }
    // Not proven (phase unknown / receipt missing): keep the last
    // proven phase and surface the uncertainty.
    setState((s) => ({
      ...s,
      phase: s.transaction
        ? (phaseFromServer(s.transaction.phase) ?? s.phase)
        : "failed",
      error: {
        stage: "confirming",
        message: "The backend did not return a verifiable commit receipt.",
      },
    }));
    return { ok: false, reason: "failed", message: "No verifiable receipt." };
  }, [state.transaction, client, clearTimer, stopTracking, refreshStatus]);

  const rollback = useCallback(
    async (reason?: string): Promise<FetchResult<unknown>> => {
      const tx = state.transaction;
      if (!tx) {
        setState((s) => ({
          ...s,
          phase: "failed",
          error: {
            stage: "rolling-back",
            message: "No active transaction to roll back.",
          },
        }));
        return {
          ok: false,
          reason: "failed",
          message: "No active transaction.",
        };
      }
      setState((s) => ({ ...s, phase: "rolling-back" }));
      clearTimer();
      const r = await client.configRollback(tx.id, reason);
      if (!r.ok) {
        // Refused rollback: keep the FACTUAL server phase — the editor
        // must not claim a rollback that did not happen.
        setState((s) => ({
          ...s,
          phase: s.transaction
            ? (phaseFromServer(s.transaction.phase) ?? s.phase)
            : "failed",
          error: {
            stage: "rolling-back",
            message: r.message,
            status: r.status,
          },
        }));
        return r;
      }
      // Same-id rule: only a receipt bound to THIS transaction id
      // proves the rollback.
      const terminal =
        r.data && r.data.transactionId === tx.id ? outcomePhase(r.data) : null;
      if (terminal === "rolled-back") {
        stopTracking();
        lastTerminalId.current = tx.id;
        setState((s) => ({
          ...s,
          phase: "rolled-back",
          transaction: undefined,
          deadline: null,
          remainingSeconds: null,
        }));
        void refreshStatus();
        return r;
      }
      setState((s) => ({
        ...s,
        phase: s.transaction
          ? (phaseFromServer(s.transaction.phase) ?? s.phase)
          : "failed",
        error: {
          stage: "rolling-back",
          message: "The backend did not return a verifiable rollback receipt.",
        },
      }));
      return { ok: false, reason: "failed", message: "No verifiable receipt." };
    },
    [state.transaction, client, clearTimer, stopTracking],
  );

  const reset = useCallback(() => {
    clearTimer();
    stopTracking();
    lastTerminalId.current = null;
    setState({
      phase: "idle",
      clockOffsetMs: 0,
      deadline: null,
      remainingSeconds: null,
    });
  }, [clearTimer, stopTracking]);

  return { state, diffAndApply, confirm, rollback, reset, refreshStatus };
}
