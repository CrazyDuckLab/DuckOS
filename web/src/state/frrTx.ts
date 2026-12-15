/**
 * FRR transaction state (Priority A, outputs/codex-handoff-f94ed28
 * REPORT finding 1): the FRR apply/confirm/rollback channel is its OWN
 * transactional surface (agent journal, 5-minute window), separate
 * from the config Safe Apply. The editors' direct actions return the
 * accepted transaction; this hook owns everything after it:
 *
 *   awaiting-confirmation → confirm() → committed
 *                         → rollback() → rolled-back
 *                         → server outcome → committed / rolled-back
 *                         → no retained outcome → resolved (neutral)
 *
 * The authoritative phase always comes from GET /api/v1/frr (the
 * agent's durable journal); a dialog close, a page reopen and a
 * browser refresh re-read it, so the operator sees the real pending
 * with the SERVER id, deadline and allowed actions. One instance per
 * page keeps the banner alive after the editor dialog closes.
 *
 * Outcome honesty (outputs/codex-handoff-bdfbf9a-reaccept): the
 * disappearance of a pending has SEVERAL possible stories — confirmed
 * by another operator, rolled back by another session or by the expiry
 * handler — and the bare disappearance proves none of them. The page
 * correlates the pending it knew against the journal's authoritative
 * outcome tail (transaction.outcomes): committed and rolled-back are
 * shown as such; a pending with no retained outcome resolves to the
 * neutral "resolved" state, never to an invented rollback.
 *
 * Terminal receipts are correlated too: the operator's own Confirm /
 * Rollback receipt is authoritative for ITS transaction only. A server
 * response that postdates the receipt supersedes it — the durable
 * recoveryRequired latch, a different pending from another session,
 * and a pending that disappeared with a retained outcome all update
 * the view; an in-flight snapshot of the SAME pending (fetched before
 * the receipt, a static mock) never undoes it.
 *
 * Recovery (outputs/codex-handoff-da7dbeb-reaccept): the journal can
 * report recovery-required — pendingPhase "recovery-required" or the
 * standalone {wired, recoveryRequired:true} document the real backend
 * emits when the durable journal cannot be read. It renders as its OWN
 * state and supersedes any local terminal view; apply and rollback are
 * refused until the agent reopens the journal, and the surface offers
 * the contract action: re-reading the authoritative state.
 *
 * Expiry honesty: while the journal still reports the pending, a past
 * deadline only CLOSES the confirm window (remainingSeconds floors at
 * 0) — the hook never claims the auto-rollback it has not seen. The
 * bounded status poll keeps the view current without user action, so
 * the window's proven server outcome lands on the page by itself.
 *
 * Status ordering (outputs/codex-handoff-8ddb19c-reaccept): the poll,
 * a manual re-read and the read after an apply OVERLAP, and the
 * network does not preserve their order. Every status read carries
 * the sequence number of its START; a response applies only when no
 * later-started read has already landed (an older response arriving
 * last is dropped — it must not replace a newer pending with the one
 * the server already replaced). The sequence is the client's ordering
 * of the reads; the later-started read is treated as the fresher
 * observation, and the bounded poll re-reads while a pending lives.
 * A local acceptance — the apply receipt, a Confirm/Rollback POST,
 * reset, unmount — bumps a generation: a read started before it
 * predates it and loses the right to change the current state, even
 * when it lands after a newer response. Reads started inside an
 * action's window keep the receipt rules above. A failed read that is
 * not superseded keeps the last proven phase untouched and surfaces
 * the communication failure through `error`; the next applied read
 * clears it. A failed read superseded by an applied response is
 * dropped — the newer response already proved the channel. On an
 * idle surface the failure is recorded but claims no transaction: the
 * surface stays idle and the server's own refusal reaches the operator
 * at apply time.
 */
import { useCallback, useEffect, useRef, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";

export type FrrPhase =
  | "idle"
  | "applying"
  | "awaiting-confirmation"
  | "confirming"
  | "rolling-back"
  | "committed"
  | "rolled-back"
  | "expired"
  | "recovery-required"
  | "resolved";

export interface FrrTxState {
  phase: FrrPhase;
  id: string;
  /** Server deadline (epoch ms), null when the phase has none. */
  deadline: number | null;
  remainingSeconds: number | null;
  error: string | null;
}

export interface FrrTxApi {
  state: FrrTxState;
  /** Adopt the transaction an editor's direct action just accepted. */
  adopt: (
    tx: { id?: string; phase?: string; deadline?: string },
    now?: Date,
  ) => void;
  /** Re-read the authoritative state from GET /api/v1/frr. */
  refresh: () => Promise<void>;
  confirm: () => Promise<FetchResult<unknown>>;
  rollback: () => Promise<FetchResult<unknown>>;
  reset: () => void;
}

type FrrOutcomeView = {
  id?: string;
  result?: string;
  completedAt?: string;
};

type FrrStatusDoc = {
  status?: Record<string, unknown>;
  transaction?: {
    wired?: boolean;
    pending?: boolean;
    pendingID?: string;
    pendingPhase?: string;
    deadline?: string;
    currentID?: string;
    /** Real backend: journal cannot be read (state.ErrRecovery). */
    recoveryRequired?: boolean;
    /** Authoritative outcome tail (newest first, bounded). */
    outcomes?: FrrOutcomeView[];
  };
};

const empty: FrrTxState = {
  phase: "idle",
  id: "",
  deadline: null,
  remainingSeconds: null,
  error: null,
};

/** The poll keeps the page current without user action (expiry
 * outcomes, other sessions' confirms). Bounded and pending-scoped. */
const autoPollMs = 5000;

export function useFrrTransaction(client: APIClient): FrrTxApi {
  const [state, setState] = useState<FrrTxState>(empty);
  const timer = useRef<number | null>(null);
  const deadline = useRef<number | null>(null);
  // The operator's own receipt, correlated to ITS transaction and the
  // moment it landed — never a global block on later server truth.
  const terminalRef = useRef<{ id: string; decidedAt: number } | null>(null);
  // The last pending this surface knew, for outcome correlation when
  // the pending disappears without a local receipt — and WHERE the id
  // came from: an apply receipt is itself a durable admission, a
  // status observation can vanish without a story.
  const lastPendingId = useRef<string>("");
  const idSource = useRef<"none" | "apply" | "status">("none");
  const refreshRef = useRef<() => Promise<void>>(async () => {});
  // Status ordering: `seq` is the start counter of the status reads,
  // `appliedSeq` the latest start whose response was applied (a
  // response that started before it is older and is dropped), and
  // `generation` the local-acceptance epoch a read must still belong
  // to when its response lands.
  const order = useRef({ seq: 0, appliedSeq: 0, generation: 0 });

  const clearTimer = useCallback(() => {
    if (timer.current !== null) {
      window.clearInterval(timer.current);
      timer.current = null;
    }
    deadline.current = null;
  }, []);

  const tick = useCallback(() => {
    setState((s) => {
      if (s.deadline === null) return s;
      const remaining = Math.max(
        0,
        Math.floor((s.deadline - Date.now()) / 1000),
      );
      if (remaining === s.remainingSeconds) return s;
      return { ...s, remainingSeconds: remaining };
    });
  }, []);

  const startCountdown = useCallback(
    (ms: number) => {
      clearTimer();
      deadline.current = ms;
      if (ms <= Date.now()) {
        // Closed window: surface the deadline floored at 0 and stop —
        // no interval keeps ticking on a window that cannot reopen.
        setState((s) => ({ ...s, deadline: ms, remainingSeconds: 0 }));
        return;
      }
      setState((s) => ({ ...s, deadline: ms }));
      tick();
      timer.current = window.setInterval(tick, 1000);
    },
    [clearTimer, tick],
  );

  const applyServer = useCallback(
    (doc: FrrStatusDoc, fetchedAt?: number) => {
      const tx = doc.transaction ?? {};
      // The durable recovery latch supersedes everything — including a
      // local terminal receipt: after the journal latches, the previous
      // committed/rolled-back view no longer describes the server.
      if (tx.recoveryRequired || tx.pendingPhase === "recovery-required") {
        terminalRef.current = null;
        clearTimer();
        setState((s) => ({
          ...s,
          phase: "recovery-required",
          id: tx.pendingID ?? s.id,
          deadline: null,
          remainingSeconds: null,
          error: null,
        }));
        return;
      }
      if (tx.pending && tx.pendingID) {
        // An in-flight snapshot of the SAME pending this surface
        // already holds a receipt for (a static mock, a GET that was
        // fetched before the operator's POST landed): the receipt is
        // the newer truth for that id.
        if (terminalRef.current && tx.pendingID === terminalRef.current.id) {
          clearTimer();
          return;
        }
        // A different pending — another session's transaction. Adopt
        // it as server truth.
        terminalRef.current = null;
        lastPendingId.current = tx.pendingID;
        idSource.current = "status";
        const phase =
          tx.pendingPhase === "awaiting-confirmation"
            ? "awaiting-confirmation"
            : "applying";
        setState((s) => ({
          ...s,
          phase: phase as FrrPhase,
          id: tx.pendingID ?? "",
          error: null,
        }));
        if (tx.deadline && tx.deadline !== "0001-01-01T00:00:00Z") {
          const ms = new Date(tx.deadline).getTime();
          if (!Number.isNaN(ms)) {
            startCountdown(ms);
            return;
          }
        }
        clearTimer();
        setState((s) => ({ ...s, deadline: null, remainingSeconds: null }));
        return;
      }
      // No durable pending. A response fetched BEFORE the operator's
      // receipt landed carries only pre-receipt state — keep the
      // receipt's view (freshness of the concrete answer).
      if (
        terminalRef.current &&
        fetchedAt !== undefined &&
        fetchedAt < terminalRef.current.decidedAt
      ) {
        clearTimer();
        return;
      }
      // Correlate: what did the journal record for the pending this
      // surface knew? A retained outcome is the server-proven story.
      // Without one, the id's SOURCE decides: a pending this surface
      // observed through the status read that is now gone without an
      // outcome resolves to the neutral state (the bare disappearance
      // proves nothing) — while a pending this surface adopted from
      // the apply receipt stays awaiting, because the receipt itself
      // is the server's durable admission and the follow-up read may
      // simply have raced the journal write.
      const knownId = terminalRef.current?.id || lastPendingId.current;
      const outcome = (tx.outcomes ?? []).find((o) => o.id === knownId);
      clearTimer();
      if (!knownId) {
        // This surface never held a pending: nothing to correlate.
        setState((s) => ({ ...s, deadline: null, remainingSeconds: null }));
        return;
      }
      if (outcome?.result === "committed") {
        terminalRef.current = { id: knownId, decidedAt: Date.now() };
        setState((s) => ({
          ...s,
          phase: "committed",
          id: knownId,
          deadline: null,
          remainingSeconds: null,
          error: null,
        }));
        return;
      }
      if (outcome?.result === "rolled-back") {
        terminalRef.current = { id: knownId, decidedAt: Date.now() };
        setState((s) => ({
          ...s,
          phase: "rolled-back",
          id: knownId,
          deadline: null,
          remainingSeconds: null,
          error: null,
        }));
        return;
      }
      if (terminalRef.current) {
        // A local receipt with no counter-evidence keeps its phase —
        // the receipt already proved this outcome server-side.
        return;
      }
      if (idSource.current === "apply") {
        // The apply receipt admitted this transaction; without
        // counter-evidence it stays pending (the follow-up read may
        // race the journal write). The poll resolves the real outcome.
        return;
      }
      terminalRef.current = null;
      setState((s) => ({
        ...s,
        phase: "resolved",
        id: knownId,
        deadline: null,
        remainingSeconds: null,
        error: null,
      }));
    },
    [clearTimer, startCountdown],
  );

  const refresh = useCallback(async () => {
    const seq = ++order.current.seq;
    const generation = order.current.generation;
    const fetchedAt = Date.now();
    const r = await client.fetch<FrrStatusDoc>(
      APIClient.ENDPOINTS.frr,
      null,
      {},
    );
    // A read started before a local acceptance (apply receipt, an
    // action POST, reset) or before the unmount predates it: it never
    // changes the state that acceptance established.
    if (generation !== order.current.generation) return;
    // A later-started read already landed: this response is older.
    if (seq < order.current.appliedSeq) return;
    if (!r.ok) {
      // Latest read failed: keep the last proven phase untouched (a
      // failed read is never a rollback) and let the operator SEE the
      // communication failure.
      const message = r.message || "FRR status is unreachable.";
      setState((s) => (s.error === message ? s : { ...s, error: message }));
      return;
    }
    order.current.appliedSeq = seq;
    setState((s) => (s.error === null ? s : { ...s, error: null }));
    applyServer((r.data ?? {}) as FrrStatusDoc, fetchedAt);
  }, [client, applyServer]);

  refreshRef.current = refresh;

  const adopt = useCallback(
    (tx: { id?: string; phase?: string; deadline?: string }, now?: Date) => {
      if (!tx.id) return;
      // `now` is accepted for call compatibility; the authoritative
      // status read drives every server-derived transition itself.
      void now;
      // A NEW locally accepted transaction: every status read started
      // before this receipt predates it.
      order.current.generation += 1;
      terminalRef.current = null;
      lastPendingId.current = tx.id;
      idSource.current = "apply";
      setState((s) => ({
        ...s,
        phase: "awaiting-confirmation",
        id: tx.id ?? "",
        error: null,
      }));
      if (tx.deadline) {
        const ms = new Date(tx.deadline).getTime();
        if (!Number.isNaN(ms)) startCountdown(ms);
        return;
      }
      // No deadline in the apply response: re-read the authoritative
      // status once; its deadline drives the countdown.
      void refresh();
    },
    [startCountdown, refresh],
  );

  const confirm = useCallback(async () => {
    if (!state.id) {
      return {
        ok: false as const,
        reason: "failed" as const,
        message: "no FRR transaction is pending",
        status: 0,
      };
    }
    // A local action on the accepted transaction: reads started before
    // it predates the action (a stale pending snapshot must not reopen
    // the window while this POST is in flight).
    order.current.generation += 1;
    setState((s) => ({ ...s, phase: "confirming", error: null }));
    const r = await client.frrConfirm(state.id);
    if (!r.ok) {
      setState((s) => ({
        ...s,
        phase: "awaiting-confirmation",
        error: r.message ?? "confirm refused",
      }));
      return r;
    }
    terminalRef.current = { id: state.id, decidedAt: Date.now() };
    setState((s) => ({
      ...s,
      phase: "committed",
      deadline: null,
      remainingSeconds: null,
    }));
    clearTimer();
    return r;
  }, [client, state.id, clearTimer]);

  const rollback = useCallback(async () => {
    if (!state.id) {
      return {
        ok: false as const,
        reason: "failed" as const,
        message: "no FRR transaction is pending",
        status: 0,
      };
    }
    // Same local-action barrier as confirm.
    order.current.generation += 1;
    setState((s) => ({ ...s, phase: "rolling-back", error: null }));
    const r = await client.fetch<unknown>(
      APIClient.ENDPOINTS.frrRollback,
      null,
      {
        method: "POST",
        body: { id: state.id } as unknown as Record<string, unknown>,
      },
    );
    if (!r.ok) {
      setState((s) => ({
        ...s,
        phase: "awaiting-confirmation",
        error: r.message ?? "rollback refused",
      }));
      return r;
    }
    terminalRef.current = { id: state.id, decidedAt: Date.now() };
    setState((s) => ({
      ...s,
      phase: "rolled-back",
      deadline: null,
      remainingSeconds: null,
    }));
    clearTimer();
    return r;
  }, [client, state.id, clearTimer]);

  const reset = useCallback(() => {
    // Reset forgets the transaction view: reads started before it must
    // not resurrect it.
    order.current.generation += 1;
    clearTimer();
    terminalRef.current = null;
    lastPendingId.current = "";
    idSource.current = "none";
    setState(empty);
  }, [clearTimer]);

  // Reopen surface: on first mount, adopt a durable pending if the
  // agent holds one (a dialog closed or a browser refresh must show
  // the real transaction).
  useEffect(() => {
    void refresh();
    return () => {
      // Unmount invalidates the reads still in flight: none of them
      // may set state — or start a countdown interval nobody clears.
      order.current.generation += 1;
      clearTimer();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // The bounded poll keeps the view current without user action: the
  // window's proven outcome, another session's confirm — both land on
  // the page by themselves. Only a live pending needs the poll.
  useEffect(() => {
    if (state.phase !== "awaiting-confirmation" && state.phase !== "applying") {
      return;
    }
    const t = window.setInterval(() => {
      void refreshRef.current();
    }, autoPollMs);
    return () => window.clearInterval(t);
  }, [state.phase, state.id]);

  return { state, adopt, refresh, confirm, rollback, reset };
}
