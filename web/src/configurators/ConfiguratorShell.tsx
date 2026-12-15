/**
 * DuckOS V1 — generic configurator shell.
 *
 * Every mutation-capable V1 page has the same lifecycle:
 *   list → form (create / edit) → diff → apply → confirm | rollback
 *
 * This shell renders that lifecycle. Per-kind configurators
 * pass:
 *   - the typed list page (ObjectsPage)
 *   - the per-kind create/edit form (a React node)
 *   - the diff intent builder (kind → ConfigIntent)
 *
 * The shell owns:
 *   - the modal wrapper (Dialog / ConfirmDialog)
 *   - the Safe Apply phase indicator
 *   - the "Apply" / "Confirm" / "Rollback" buttons
 *   - the result / failure surfaces
 *
 * Use SafeApplyApi from useSafeApply(client).
 */
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { APIClient, type FetchResult } from "../api/client";
import { useFrrTransaction } from "../state/frrTx";
import type { ConfigIntent } from "../api/types";
import type { Messages } from "../i18n/messages";
import { Dialog } from "../components/forms/Dialog";
import type { SafeApplyApi } from "../state/safeApply";
import type { FrrTxApi } from "../state/frrTx";

export type ConfiguratorMode = "create" | "edit" | "delete";

export interface ConfiguratorShellProps {
  api: SafeApplyApi;
  /** i18n bundle (reserved for future localisation of modal copy). */
  bundle?: Messages;
  /** APIClient (reserved for direct non-Safe-Apply fallbacks). */
  client?: APIClient;
  /** Initial intent that the form has built. */
  buildIntent: () => ConfigIntent;
  /** Whether the operator can currently act. */
  canApply: boolean;
  /** Title for the action modal. */
  actionTitle: string;
  /** Body shown above the form (explains what will happen). */
  actionBody?: ReactNode;
  /** Form rendered inside the modal. */
  form: ReactNode;
  /** Close handler for the modal. */
  onClose: () => void;
  /** Optional override for the apply note. */
  applyNote?: string;
  /** When set, use a direct (non-Safe-Apply) call (e.g. for destructive
   * actions that bypass the transaction). */
  direct?: {
    label: string;
    action: () => Promise<FetchResult<unknown>>;
    dangerous?: boolean;
  };
  /** Hide the standard "Validate & apply" Safe Apply button: for kinds
   * whose backend is not the config diff, the Safe Apply path is
   * refused by the backend ("unsupported desired object kind"). */
  suppressSafeApply?: boolean;
  /** FRR transaction surface (Priority A): when the direct action
   * accepts an FRR transaction, the shell owns the pending — the
   * Confirm/Rollback buttons and the countdown come from the SERVER
   * transaction (id, phase, deadline), never invented locally. */
  frr?: FrrTxApi;
}

export function ConfiguratorShell({
  api,
  client,
  buildIntent,
  canApply,
  actionTitle,
  actionBody,
  form,
  onClose,
  applyNote,
  direct,
  suppressSafeApply,
  frr,
}: ConfiguratorShellProps) {
  const [open, setOpen] = useState(true);
  const [directBusy, setDirectBusy] = useState(false);
  const [directError, setDirectError] = useState<string | null>(null);
  // The FRR transaction surface: the page passes its own instance so
  // the pending banner survives the dialog close; a shell without one
  // (tests, lightweight embedders) instantiates a fallback bound to
  // the SAME fetch the operator's session uses.
  const fallbackClient = useMemo(
    () => client ?? new APIClient({ token: "", locale: "en" }),
    [client],
  );
  const internalFrr = useFrrTransaction(fallbackClient);
  const frrApi = frr ?? internalFrr;
  const frrRef = useRef(frrApi);
  frrRef.current = frrApi;
  // Transaction reopen surface: on mount, pull the live Safe Apply
  // status. A pending the Engine already holds (admitted before this
  // dialog opened, or left over from a restart) is adopted by the hook
  // and rendered below with the SERVER phase and SERVER-allowed
  // actions — never a locally invented one.
  useEffect(() => {
    void api.refreshStatus();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const close = useCallback(() => {
    setOpen(false);
    onClose();
  }, [onClose]);

  async function apply() {
    const intent = buildIntent();
    await api.diffAndApply(intent, { note: applyNote });
  }

  const phase = api.state.phase;
  const remaining = api.state.remainingSeconds ?? 0;
  const phaseLabel = phaseLabelFor(phase, remaining);
  // Server-authoritative actions: when the backend declares them the
  // buttons obey; an absent list falls back to the phase itself.
  const actions = api.state.transaction?.supportedActions ?? [];
  const serverAllows = (a: string) =>
    actions.length === 0 || actions.includes(a);
  // The reopen banner shows only a LIVE server pending: once this
  // surface reached a terminal (the receipt says committed/rolled-back),
  // the stale status snapshot must not keep advertising the finished
  // transaction — the phase pill below is the factual state.
  const serverTransaction =
    phase !== "applied" && phase !== "rolled-back" && phase !== "failed"
      ? (api.state.status?.pending ?? null)
      : null;

  return (
    <Dialog
      open={open}
      onClose={close}
      title={actionTitle}
      description={
        actionBody ?? (
          <p className="v1-mute">
            Changes go through the Safe Apply workflow:
            <strong> validate → apply → confirm</strong>. Confirm within the
            commit-confirmed window or the transaction is automatically rolled
            back.
          </p>
        )
      }
      primary={
        suppressSafeApply
          ? undefined
          : phase === "applied" || phase === "rolled-back"
            ? { label: "Done", onAction: close }
            : phase === "awaiting-confirmation"
              ? {
                  label:
                    remaining > 0
                      ? `Confirm (${remaining}s left)`
                      : "Window expired",
                  onAction: () => {
                    void api.confirm();
                  },
                  variant: "primary",
                  disabled: remaining <= 0 || !serverAllows("confirm"),
                }
              : {
                  label: "Validate & apply",
                  onAction: () => {
                    void apply();
                  },
                  variant: "primary",
                  disabled:
                    !canApply ||
                    phase === "diffing" ||
                    phase === "applying" ||
                    phase === "confirming" ||
                    phase === "rolling-back",
                }
      }
      secondary={
        phase === "awaiting-confirmation"
          ? {
              label: "Rollback",
              onAction: () => {
                void api.rollback("operator changed mind");
              },
            }
          : { label: "Cancel", onAction: close }
      }
    >
      <div className="v1-stack">
        {serverTransaction && (
          <div className="v1-pill" data-tone="info" aria-live="polite">
            Reopened server transaction {serverTransaction.id} — phase{" "}
            {serverTransaction.phase}
            {serverTransaction.supportedActions.length > 0 &&
              `; allowed: ${serverTransaction.supportedActions.join(", ")}`}
          </div>
        )}
        {phase !== "idle" && phase !== "applied" && phase !== "rolled-back" && (
          <div
            className="v1-pill"
            data-tone={phaseTone(phase)}
            aria-live="polite"
          >
            {phaseLabel}
          </div>
        )}
        {form}
        {api.state.error && (
          <div className="v1-pill" data-state="bad">
            {api.state.error.stage}: {api.state.error.message}
          </div>
        )}
        {api.state.connectionError && (
          <div className="v1-pill" data-state="bad" role="status">
            {api.state.connectionError}
          </div>
        )}
        {phase === "applied" && (
          <div className="v1-pill" data-state="good">
            Confirmed — the system is at the new revision.
          </div>
        )}
        {phase === "rolled-back" && (
          <div className="v1-pill" data-state="warn">
            Rolled back — the system is at the original revision.
          </div>
        )}
        {direct && frrApi.state.phase !== "idle" && (
          <div className="v1-stack">
            {(frrApi.state.phase === "awaiting-confirmation" ||
              frrApi.state.phase === "confirming" ||
              frrApi.state.phase === "rolling-back") && (
              <>
                <div
                  className="v1-pill"
                  data-tone={
                    frrApi.state.phase === "awaiting-confirmation"
                      ? "warn"
                      : "info"
                  }
                  aria-live="polite"
                >
                  {`FRR transaction ${frrApi.state.id.slice(0, 12)} — ${
                    frrApi.state.phase === "awaiting-confirmation"
                      ? frrApi.state.remainingSeconds === 0
                        ? // The journal still holds the pending but its
                          // window is past: show the closed window and
                          // await the PROVEN outcome — no invented
                          // rollback (REPORT finding 5).
                          "awaiting confirmation — the confirm window closed, awaiting the server outcome"
                        : `awaiting confirmation${
                            frrApi.state.remainingSeconds !== null
                              ? `, ${frrApi.state.remainingSeconds}s remaining`
                              : ""
                          }`
                      : frrApi.state.phase
                  }`}
                </div>
                <div className="v1-row">
                  <button
                    type="button"
                    className="v1-btn"
                    data-variant="primary"
                    data-testid="frr-confirm"
                    disabled={
                      frrApi.state.phase !== "awaiting-confirmation" ||
                      // A proven-closed window refuses confirm before
                      // the server does.
                      frrApi.state.remainingSeconds === 0
                    }
                    onClick={() => void frrApi.confirm()}
                  >
                    Confirm
                  </button>
                  <button
                    type="button"
                    className="v1-btn"
                    data-testid="frr-rollback"
                    disabled={frrApi.state.phase !== "awaiting-confirmation"}
                    onClick={() => void frrApi.rollback()}
                  >
                    Rollback
                  </button>
                </div>
              </>
            )}
            {frrApi.state.phase === "committed" && (
              <div className="v1-pill" data-state="good">
                Confirmed — FRR is at the new configuration.
              </div>
            )}
            {frrApi.state.phase === "rolled-back" && (
              <div className="v1-pill" data-state="warn">
                Rolled back — FRR is at the previous configuration.
              </div>
            )}
            {frrApi.state.phase === "expired" && (
              <div className="v1-pill" data-state="warn">
                The confirmation window closed — the server resolved the pending
                transaction (auto-rollback); FRR is at the last confirmed
                configuration.
              </div>
            )}
            {frrApi.state.phase === "resolved" && (
              <div className="v1-pill" data-state="warn">
                The transaction is no longer pending — the journal retained no
                outcome for it, so the page does not claim a rollback or a
                commit. Verify FRR's running configuration or re-read the state.
              </div>
            )}
            {frrApi.state.phase === "recovery-required" && (
              <div className="v1-stack">
                <div className="v1-pill" data-state="bad" role="status">
                  FRR transaction journal requires recovery — the durable
                  journal could not be read (state requires recovery; reopen and
                  inspect durable journal). Apply, confirm and rollback are
                  refused until the agent reopens the journal.
                </div>
                <div className="v1-row">
                  {/* The contract recovery action available from the
                      page: re-read the authoritative state after the
                      agent reopens the journal. */}
                  <button
                    type="button"
                    className="v1-btn"
                    data-testid="frr-recovery-refresh"
                    onClick={() => void frrApi.refresh()}
                  >
                    Re-read state
                  </button>
                </div>
              </div>
            )}
            {frrApi.state.error && (
              <div className="v1-pill" data-state="bad" role="status">
                {frrApi.state.error}
              </div>
            )}
          </div>
        )}
        {direct && (
          <>
            {directError && (
              <div className="v1-pill" data-state="bad">
                {directError}
              </div>
            )}
            {!(frrApi.state.phase === "awaiting-confirmation") && (
              <button
                type="button"
                className="v1-btn"
                data-variant={direct.dangerous ? "danger" : "primary"}
                disabled={directBusy || !canApply}
                onClick={async () => {
                  setDirectBusy(true);
                  setDirectError(null);
                  const r = await direct.action();
                  setDirectBusy(false);
                  if (!r.ok) {
                    setDirectError(r.message);
                    return;
                  }
                  // An accepted FRR transaction keeps the dialog open in
                  // the pending phase: Confirm/Rollback are rendered from
                  // the SERVER transaction below. Closing here lost the
                  // operator's confirmation affordance entirely (live
                  // witness: outputs/codex-handoff-f94ed28 REPORT
                  // finding 1 — the red component test).
                  const data = (
                    r as {
                      data?: {
                        transaction?: {
                          id?: string;
                          phase?: string;
                          deadline?: string;
                        };
                      };
                    }
                  ).data;
                  const tx = data?.transaction;
                  if (tx?.id) {
                    frrRef.current.adopt(tx);
                    return;
                  }
                  close();
                }}
              >
                {direct.label}
              </button>
            )}
          </>
        )}
      </div>
    </Dialog>
  );
}

function phaseLabelFor(
  phase: import("../state/safeApply").Phase,
  remainingSeconds: number,
): string {
  switch (phase) {
    case "idle":
      return "Idle";
    case "diffing":
      return "Diffing…";
    case "diffed":
      return "Diffed";
    case "applying":
      return "Applying…";
    case "awaiting-confirmation":
      return `Awaiting confirmation — ${remainingSeconds}s remaining`;
    case "confirming":
      return "Confirming…";
    case "rolling-back":
      return "Rolling back…";
    case "recovery-required":
      return "Recovery required — the Agent reports unknown live state";
    case "applied":
      return "Applied";
    case "rolled-back":
      return "Rolled back";
    case "failed":
      return "Failed";
  }
}

function phaseTone(
  phase: import("../state/safeApply").Phase,
): "good" | "warn" | "bad" | "unknown" {
  switch (phase) {
    case "awaiting-confirmation":
      return "warn";
    case "diffing":
    case "applying":
    case "confirming":
    case "rolling-back":
      return "unknown";
    case "recovery-required":
      return "bad";
    case "failed":
      return "bad";
    default:
      return "unknown";
  }
}
