/**
 * api/configContract.ts — THE one adaptation point between the Go
 * Safe Apply payloads (internal/engine/config.go) and the UI.
 *
 * Everything the interface renders about a transaction — its phase,
 * its deadline, its allowed actions — is derived here from the
 * production payload shapes, never from ad-hoc field reads:
 *
 *   GET  /api/v1/config/status   → engine.ConfigStatus  (pending.id/.phase,
 *                                  outcomes, serverTime)
 *   POST /api/v1/config/apply    → engine.PublicTransaction (id, ISO deadline,
 *                                  HTTP 202 active / 200 sync terminal)
 *   POST /api/v1/config/confirm  → engine.ApplyOutcome (transactionId, receipt)
 *   POST /api/v1/config/rollback → engine.ApplyOutcome (transactionId, receipt)
 *   POST /api/v1/config/diff     → engine.ConfigDiff (baseRevision precondition)
 *
 * Resilience rules encoded here (P1 rework 095d156):
 *   - A deadline is an absolute SERVER timestamp; the countdown uses the
 *     server clock captured with the response, never the local clock alone.
 *   - Missing, stale or undecodable data never ADVANCES a phase: callers
 *     keep the last proven phase. A stopped countdown alone is not a
 *     rollback.
 *   - Terminal outcomes come only from receipts (or outcome rows) bound
 *     to the SAME transaction id.
 */
import type {
  ConfigApplyOutcome,
  ConfigApplyResponse,
  ConfigOutcome,
  ConfigStatus,
  ConfigTransaction,
} from "./types";

export type ServerPhase =
  | "prepared"
  | "applying"
  | "awaiting-confirmation"
  | "rolling-back"
  | "recovery-required"
  | "committed"
  | "rolled-back"
  | string;

/** UI-facing view of one transaction (local apply or server pending). */
export interface TransactionView {
  id: string;
  phase: ServerPhase;
  supportedActions: string[];
  /** Epoch ms (client clock adjusted by the server offset) or null. */
  deadlineEpochMs: number | null;
  /** Server-computed remainder in ms when the payload carried one. */
  remainingMs: number | null;
  baseRevision: string;
  candidateRevision?: string;
  requestId?: string;
}

/**
 * Clock offset: clientNow - serverEpochMs at response time. A later
 * countdown computes serverNow ≈ Date.now() - offsetMs, so a skewed
 * browser clock cannot extend or cut the operator window.
 */
export function clockOffsetMs(serverEpochMs: number | undefined): number {
  if (!serverEpochMs || !Number.isFinite(serverEpochMs)) return 0;
  return Date.now() - serverEpochMs;
}

/** Absolute ISO deadline → epoch ms on the server clock. */
export function deadlineEpochMs(
  deadline: string | undefined,
  offsetMs: number,
): number | null {
  if (!deadline) return null;
  const parsed = Date.parse(deadline);
  if (!Number.isFinite(parsed)) return null;
  // deadline (server wall clock) expressed on the local timeline:
  // server wall epoch + (local now - server epoch reading).
  return parsed + offsetMs;
}

function actionsOf(list: string[] | undefined): string[] {
  return Array.isArray(list) ? list.filter((a) => typeof a === "string") : [];
}

/** Adapt a pending (status payload) into a UI view; null when absent. */
export function pendingView(
  pending: ConfigTransaction | null | undefined,
  offsetMs: number,
): TransactionView | null {
  if (!pending || typeof pending.id !== "string" || !pending.id) return null;
  return {
    id: pending.id,
    phase: pending.phase,
    supportedActions: actionsOf(pending.supportedActions),
    deadlineEpochMs: deadlineEpochMs(pending.deadline, offsetMs),
    remainingMs:
      typeof pending.remainingMs === "number" ? pending.remainingMs : null,
    baseRevision: pending.baseRevision ?? "",
    candidateRevision: pending.candidate?.id,
    requestId: pending.requestId,
  };
}

/** Adapt an Apply response (Go PublicTransaction) into a UI view. */
export function applyTransactionView(
  payload: ConfigApplyResponse,
  offsetMs: number,
): TransactionView {
  return {
    id: payload.id,
    phase: payload.phase,
    supportedActions: actionsOf(payload.supportedActions),
    deadlineEpochMs: deadlineEpochMs(payload.deadline, offsetMs),
    remainingMs:
      typeof payload.remainingMs === "number" ? payload.remainingMs : null,
    baseRevision: payload.baseRevision ?? "",
    candidateRevision: payload.candidate?.id,
    requestId: payload.requestId,
  };
}

/**
 * The durable outcome row bound to a transaction id, if the journal
 * currently retains it. Retention is bounded — absence is NOT evidence
 * of success or failure; callers must not invent a terminal from it.
 */
export function outcomeFor(
  outcomes: ConfigOutcome[] | undefined,
  transactionId: string | undefined,
): ConfigOutcome | undefined {
  if (!transactionId || !Array.isArray(outcomes)) return undefined;
  return outcomes.find((o) => o && o.transactionId === transactionId);
}

/**
 * Map a Go ApplyOutcome (Confirm/Rollback response) to the terminal the
 * UI may PROVE. Only "committed" and "rolled-back" are terminals; a
 * missing receipt is not one (the backend answers 200 with phase
 * "unknown" when it could not verify — surfaced as an error upstream).
 */
export function outcomePhase(
  outcome: ConfigApplyOutcome | null | undefined,
): "committed" | "rolled-back" | null {
  if (!outcome) return null;
  if (outcome.phase === "committed") return "committed";
  if (outcome.phase === "rolled-back") return "rolled-back";
  return null;
}

/**
 * Whether the server pending matches the locally applied transaction —
 * the same-id rule: follow-up state is only confirmed for the very
 * transaction this client admitted.
 */
export function sameTransaction(
  view: TransactionView | null | undefined,
  pending: ConfigTransaction | null | undefined,
): boolean {
  if (!view || !pending) return false;
  return view.id === pending.id;
}

/** Extract the server clock from a status payload (0 when absent). */
export function statusClock(status: ConfigStatus | null | undefined): number {
  return clockOffsetMs(status?.serverTime?.epochMs);
}
