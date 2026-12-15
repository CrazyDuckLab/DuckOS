/**
 * DuckOS V1 — QoS / Traffic Scheduling (P067) page.
 *
 * Live QoS state through the canonical surface: last apply, classes,
 * and errors from /api/v1/qos; per-class apply runs through the
 * existing QoS Safe Apply (apply/rollback POSTs are gated by the
 * agent). This route is the scheduling view; the QoS objects editor
 * owns class CRUD.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface QosStatus {
  schemaVersion?: string;
  configured?: boolean;
  // The truthful committed-schedule evidence: /api/v1/qos carries no
  // "configured" field — the tc-owning shaper count is it (live
  // witness: the configured branch of this page never rendered).
  hasShapers?: number;
  reason?: string;
  lastApply?: { at?: string; classes?: number; result?: string };
  lastError?: string;
  classes?: Array<{ id?: string; name?: string; rateMbps?: number }>;
  // The operator-visible pending state (F2): effects are live, the
  // durable commit awaits explicit confirmation before the deadline.
  pending?: {
    awaitingConfirm?: boolean;
    confirmDeadline?: string;
    steps?: number;
  } | null;
  recoveryRequired?: boolean;
}

export function QosSchedulePage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<{
    tone: "ok" | "bad";
    text: string;
  } | null>(null);
  // The plan generator (qos-design.md): the operator names the link
  // and the rate; the engine renders the tc plan over the committed
  // classes; the preview shows the steps BEFORE the explicit apply.
  const [genLink, setGenLink] = useState("");
  const [genRate, setGenRate] = useState("100");
  const [preview, setPreview] = useState<{
    steps?: number;
    warnings?: string[];
    plan?: unknown;
  } | null>(null);
  const [genNote, setGenNote] = useState<string | null>(null);

  const load = (signal?: AbortSignal) =>
    client.fetchQos({ signal }).then(setResult);
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!result.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={result.reason === "missing" ? "missing-contract" : "error"}
          body={result.message}
        />
      </PageFrame>
    );

  const st = (result.data ?? {}) as QosStatus;
  const classes = st.classes ?? [];
  const configured = st.configured ?? (st.hasShapers ?? 0) > 0;

  const confirm = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.qosConfirm();
    setBusy(false);
    if (res.ok) {
      setNote({
        tone: "ok",
        text: "Confirmed — the pending schedule is now committed.",
      });
    } else {
      setNote({ tone: "bad", text: `Confirm refused: ${res.message}` });
    }
    await load();
  };

  const rollback = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.qosRollback();
    setBusy(false);
    if (res.ok) {
      setNote({
        tone: "ok",
        text: "Rollback accepted — the previous schedule is restored.",
      });
    } else {
      setNote({ tone: "bad", text: `Rollback refused: ${res.message}` });
    }
    await load();
  };

  const generatePlan = async () => {
    setBusy(true);
    setGenNote(null);
    setPreview(null);
    const rateKbps = Math.round(Number(genRate) * 1000);
    const res = await client.qosPlan(genLink.trim(), rateKbps);
    setBusy(false);
    if (!res.ok) {
      setGenNote(`Plan refused: ${res.message ?? "unknown error"}`);
      return;
    }
    const plan = (res.data ?? {}) as { steps?: unknown[]; warnings?: string[] };
    setPreview({
      steps: Array.isArray(plan.steps) ? plan.steps.length : 0,
      warnings: plan.warnings ?? [],
      plan: res.data,
    });
  };

  const applyGenerated = async () => {
    if (!preview?.plan) return;
    setBusy(true);
    setNote(null);
    const res = await client.qosApply(preview.plan);
    setBusy(false);
    if (res.ok) {
      setNote({
        tone: "ok",
        text: "Applied — the effects are live; confirm inside the window to commit.",
      });
      setPreview(null);
    } else {
      setNote({ tone: "bad", text: `Apply refused: ${res.message}` });
    }
    await load();
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      {note && (
        <div
          className="v1-banner"
          data-state={note.tone === "ok" ? "good" : "bad"}
          role="status"
        >
          {note.text}
        </div>
      )}
      {st.recoveryRequired && (
        <div className="v1-banner" data-state="bad" role="alert">
          QoS is in recovery-required state: an earlier operation ended
          uncertainly and the live tc state must be reconciled before any
          change. Confirm is unavailable until recovery completes.
        </div>
      )}
      {st.pending?.awaitingConfirm && !st.recoveryRequired && (
        <div className="v1-banner" data-state="warn" role="status">
          {`A schedule is applied and awaiting confirmation${
            st.pending.confirmDeadline
              ? ` — confirm before ${new Date(st.pending.confirmDeadline).toLocaleString()}`
              : ""
          } (${st.pending.steps ?? 0} step(s)).`}
        </div>
      )}
      {st.pending?.awaitingConfirm && !st.recoveryRequired && (
        <div className="v4-row" style={{ marginTop: 8 }}>
          <button
            type="button"
            className="button button-primary"
            data-testid="qos-confirm"
            disabled={busy}
            onClick={() => void confirm()}
          >
            Confirm pending schedule
          </button>
          <button
            type="button"
            className="button"
            data-testid="qos-pending-rollback"
            disabled={busy}
            onClick={() => void rollback()}
          >
            Roll back pending schedule
          </button>
        </div>
      )}
      {!configured ? (
        <>
          <div className="v1-banner" data-state="warn" role="status">
            {st.reason || "No QoS schedule is applied."}
          </div>
          <p className="v1-mute">
            Class objects are created through the objects editor (qos.class);
            applying the schedule runs through the QoS Safe Apply surface.
          </p>
        </>
      ) : (
        <>
          <RuntimeEvidencePanel
            title="Applied schedule"
            rows={[
              { key: "last apply", value: st.lastApply?.at ?? "—", mono: true },
              {
                key: "classes",
                value: st.lastApply?.classes ?? classes.length,
              },
              { key: "result", value: st.lastApply?.result ?? "—" },
            ]}
          />
          {st.lastError && (
            <div className="v1-banner" data-state="bad" role="alert">
              Last error: {st.lastError}
            </div>
          )}
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>Class</th>
                  <th>Rate</th>
                </tr>
              </thead>
              <tbody>
                {classes.map((c, i) => (
                  <tr key={c.id ?? i}>
                    <td className="v1-mono">{c.name ?? c.id ?? "—"}</td>
                    <td className="v1-mono">
                      {typeof c.rateMbps === "number"
                        ? `${c.rateMbps} Mb/s`
                        : "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="v4-row" style={{ marginTop: 8 }}>
            <button
              type="button"
              className="button"
              data-testid="qos-rollback"
              disabled={busy}
              onClick={() => void rollback()}
            >
              {busy ? "Rolling back…" : "Roll back schedule"}
            </button>
          </div>
        </>
      )}
      <p className="v1-subtle v1-fs-xs">
        The schedule is applied by the privileged tc launcher through the QoS
        Safe Apply surface; class objects are edited in the objects editor.
        Rollback restores the previous schedule from the journal.
      </p>
      <div className="v1-panel" style={{ marginTop: 16 }}>
        <h2 className="v1-h2">Plan generator</h2>
        <p className="v1-subtle v1-fs-xs">
          Renders the tc plan for one link over the committed classes. The
          preview applies nothing — the apply below is an explicit operator
          action with the usual confirm/rollback window.
        </p>
        <div className="v4-row" style={{ marginTop: 8 }}>
          <label className="v1-fs-xs v1-mute" htmlFor="qos-gen-link">
            Link
          </label>
          <input
            id="qos-gen-link"
            className="v1-input v1-mono"
            aria-label="QoS link"
            placeholder="eth2"
            value={genLink}
            onChange={(e) => setGenLink(e.target.value)}
          />
          <label className="v1-fs-xs v1-mute" htmlFor="qos-gen-rate">
            Rate (Mbps)
          </label>
          <input
            id="qos-gen-rate"
            className="v1-input v1-mono"
            aria-label="QoS rate Mbps"
            inputMode="numeric"
            value={genRate}
            onChange={(e) => setGenRate(e.target.value)}
          />
          <button
            type="button"
            className="button"
            data-testid="qos-generate"
            disabled={busy || genLink.trim().length === 0}
            onClick={() => void generatePlan()}
          >
            Generate preview
          </button>
        </div>
        {genNote && (
          <div className="v1-banner" data-state="bad" role="alert">
            {genNote}
          </div>
        )}
        {preview && (
          <div style={{ marginTop: 8 }}>
            <RuntimeEvidencePanel
              title="Plan preview"
              rows={[
                { key: "steps", value: preview.steps ?? 0 },
                {
                  key: "warnings",
                  value:
                    preview.warnings && preview.warnings.length > 0
                      ? preview.warnings.join("; ")
                      : "none",
                },
              ]}
            />
            <div className="v4-row" style={{ marginTop: 8 }}>
              <button
                type="button"
                className="button button-primary"
                data-testid="qos-apply-generated"
                disabled={busy}
                onClick={() => void applyGenerated()}
              >
                Apply this plan
              </button>
            </div>
          </div>
        )}
      </div>
    </PageFrame>
  );
}
