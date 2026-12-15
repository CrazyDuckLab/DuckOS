/**
 * DuckOS V1 — Mobile / USB WAN (P018): the cellular lifecycle.
 *
 * The page surfaces the real control plane over /api/v1/cellular*:
 * the persisted profile plan, connect/disconnect with their honest
 * outcomes, and the bounded reconnection policy counters. SIM PIN/PUK
 * states render as explicit unsupported reasons (DuckOS refuses
 * secret-bearing mmcli arguments — the unlock must happen out of
 * band), never as a fake "Enter PIN" dialog. The read-only modem
 * inventory from /api/v1/modems stays as the device-level view.
 */
import { useCallback, useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { V4PageFrame } from "../components/PageFrame";
import { v4t } from "../i18n/v4-strings";
import { useLocale } from "../i18n/useLocale";
import type { PageMeta } from "../pages/registry";

type Inventory = {
  supported: boolean;
  reason?: string;
  modems?: Array<{
    path: string;
    manufacturer?: string;
    model?: string;
    state?: string;
    operator?: string;
    technology?: string;
    signalPercent?: number;
  }>;
};

type CellularStatus = {
  planEditable?: boolean;
  controlAvailable?: boolean;
  controlReason?: string;
  supported?: boolean;
  reason?: string;
  modem?: { path?: string; manufacturer?: string; model?: string };
  sim?: { present?: boolean; state?: string; reason?: string };
  activeProfile?: string;
  state?: string;
  operator?: string;
  technology?: string;
  signalPercent?: number;
  interface?: string;
  retryAttempt?: number;
  nextRetryIn?: string;
  lastError?: string;
  bearer?: {
    connected?: boolean;
    interface?: string;
    ipv4?: string[];
    gateway?: string;
    dns?: string[];
  };
  transaction?: { id?: string; phase?: string };
  desired?: string;
  confirmWindow?: number;
};

type Plan = {
  schemaVersion: string;
  profiles: Array<{
    id: string;
    name: string;
    apn: string;
    ipType: string;
    auth: string;
    allowRoaming: boolean;
    metered: boolean;
    enabled: boolean;
  }>;
  activeProfile?: string;
  generated: number;
};

const stateTone = (v: string | undefined): "ok" | "warn" | "bad" => {
  switch (v) {
    case "connected":
      return "ok";
    case "connecting":
    case "registered":
    case "disconnecting":
      return "warn";
    case "failed":
      return "bad";
    default:
      return "warn";
  }
};

export function ModemsPage({
  page,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [inventory, setInventory] = useState<FetchResult<unknown> | null>(null);
  const [status, setStatus] = useState<CellularStatus | null>(null);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const [editing, setEditing] = useState(false);
  const [simPinValue, setSimPinValue] = useState("");
  const [simPukValue, setSimPukValue] = useState("");
  const [simNewPinValue, setSimNewPinValue] = useState("");
  const [form, setForm] = useState({
    id: "main",
    name: "Primary data SIM",
    apn: "",
    ipType: "ipv4v6",
    allowRoaming: false,
    metered: true,
  });

  const load = useCallback(
    async (ctl?: AbortController) => {
      const [st, pl] = await Promise.all([
        client.fetchCellular({ signal: ctl?.signal }),
        client.fetchCellularPlan({ signal: ctl?.signal }).catch(() => null),
      ]);
      if (st.ok) setStatus(st.data as CellularStatus);
      else {
        setStatus(null);
        setNote({
          tone: "bad",
          text: v4t(locale, "cellular.statusUnavailable"),
        });
      }
      setPlan(pl && pl.ok ? (pl.data as Plan) : null);
    },
    [client, locale],
  );

  useEffect(() => {
    const ctl = new AbortController();
    client.fetchModems({ signal: ctl.signal }).then(setInventory);
    load(ctl).catch(() => undefined);
    return () => ctl.abort();
  }, [client, load]);

  const savePlan = async () => {
    setBusy("save");
    setNote(null);
    const next: Plan = {
      schemaVersion: "1",
      profiles: [
        ...(plan?.profiles ?? []).filter((p) => p.id !== form.id),
        {
          id: form.id,
          name: form.name,
          apn: form.apn,
          ipType: form.ipType,
          auth: "none",
          allowRoaming: form.allowRoaming,
          metered: form.metered,
          enabled: true,
        },
      ],
      activeProfile: form.id,
      generated: Math.floor(Date.now() / 1000),
    };
    const res = await client.putCellularPlan(next);
    setBusy("");
    if (res.ok) {
      setEditing(false);
      setNote({ tone: "warn", text: v4t(locale, "cellular.planSaved") });
    } else {
      setNote({ tone: "bad", text: v4t(locale, "cellular.planRejected") });
    }
    await load();
  };

  const connect = async () => {
    setBusy("connect");
    setNote(null);
    const res = await client.connectCellular(plan?.activeProfile ?? "");
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
      confirmWindow?: number;
    };
    if (res.ok && body.status === "admitted") {
      setNote({
        tone: "warn",
        text: `${v4t(locale, "cellular.connectAdmitted")}${body.confirmWindow ? " (" + body.confirmWindow + "s)" : ""}`,
      });
    } else if (res.ok && body.status === "no-change") {
      setNote({ tone: "ok", text: v4t(locale, "cellular.connectOk") });
    } else if (res.ok) {
      setNote({ tone: "ok", text: v4t(locale, "cellular.connectOk") });
    } else {
      setNote({
        tone: "bad",
        text: `${v4t(locale, "cellular.connectFailed")}${body.reason ? ": " + body.reason : ""}`,
      });
    }
    await load();
  };

  const disconnect = async () => {
    setBusy("disconnect");
    setNote(null);
    const res = await client.disconnectCellular();
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
      confirmWindow?: number;
    };
    if (res.ok && body.status === "admitted") {
      setNote({
        tone: "warn",
        text: `${v4t(locale, "cellular.disconnectAdmitted")}${body.confirmWindow ? " (" + body.confirmWindow + "s)" : ""}`,
      });
    } else if (res.ok) {
      setNote({ tone: "warn", text: v4t(locale, "cellular.disconnectOk") });
    } else {
      setNote({
        tone: "bad",
        text: `${v4t(locale, "cellular.disconnectFailed")}${body.reason ? ": " + body.reason : ""}`,
      });
    }
    await load();
  };

  const txControl = async (confirm: boolean) => {
    const tx = status?.transaction;
    if (!tx?.id) return;
    setBusy(confirm ? "confirm" : "rollback");
    setNote(null);
    const res = confirm
      ? await client.confirmCellularTx(tx.id ?? "")
      : await client.rollbackCellularTx(tx.id ?? "");
    setBusy("");
    if (res.ok) {
      setNote({
        tone: "ok",
        text: v4t(
          locale,
          confirm ? "cellular.txConfirmed" : "cellular.txRolledBack",
        ),
      });
    } else {
      setNote({ tone: "bad", text: v4t(locale, "cellular.txControlFailed") });
    }
    await load();
  };

  /* SIM unlock through the ModemManager D-Bus transport. The PIN/PUK
   * ride the request body only; the refusal reason is the transport's
   * static secret-free text. */
  const unlockPin = async () => {
    setBusy("unlock-pin");
    setNote(null);
    const res = await client.unlockSimPin(simPinValue);
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
    };
    if (res.ok && body.status === "unlock-accepted") {
      setSimPinValue("");
      setNote({ tone: "ok", text: v4t(locale, "cellular.simUnlockAccepted") });
    } else {
      setNote({
        tone: "bad",
        text: `${v4t(locale, "cellular.simUnlockRefused")}${body.reason ? ": " + body.reason : ""}`,
      });
    }
    await load();
  };

  const unlockPuk = async () => {
    setBusy("unlock-puk");
    setNote(null);
    const res = await client.unlockSimPuk(simPukValue, simNewPinValue);
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
    };
    if (res.ok && body.status === "unlock-accepted") {
      setSimPukValue("");
      setSimNewPinValue("");
      setNote({ tone: "ok", text: v4t(locale, "cellular.simUnlockAccepted") });
    } else {
      setNote({
        tone: "bad",
        text: `${v4t(locale, "cellular.simUnlockRefused")}${body.reason ? ": " + body.reason : ""}`,
      });
    }
    await load();
  };

  const simBadge = () => {
    const sim = status?.sim;
    if (!sim?.present)
      return (
        <span className="v4-pill" data-kind="muted">
          {v4t(locale, "cellular.simMissing")}
        </span>
      );
    if (sim.state === "pin-locked" || sim.state === "puk-locked")
      return (
        <span className="v4-pill" data-kind="warn" title={sim.reason}>
          {sim.state}
        </span>
      );
    return (
      <span className="v4-pill" data-kind="ok">
        {sim.state || "ready"}
      </span>
    );
  };

  const inventoryBlock = () => {
    if (!inventory) return null;
    if (!inventory.ok) return null;
    const inv = inventory.data as Inventory;
    const list = inv.modems ?? [];
    if (list.length === 0) return null;
    return (
      <div className="v4-page-section">
        <div className="v4-card">
          <div className="card-head">
            <h3>{v4t(locale, "modem.colDevice")}</h3>
            <span className="meta">{list.length}</span>
          </div>
          <div className="v4-table-wrap">
            <table className="v4-table">
              <thead>
                <tr>
                  <th>{v4t(locale, "modem.colDevice")}</th>
                  <th>{v4t(locale, "modem.colState")}</th>
                  <th>{v4t(locale, "modem.colOperator")}</th>
                  <th>{v4t(locale, "modem.colTech")}</th>
                  <th>{v4t(locale, "modem.colSignal")}</th>
                </tr>
              </thead>
              <tbody>
                {list.map((m) => (
                  <tr key={m.path}>
                    <td className="v4-mono">
                      {[m.manufacturer, m.model].filter(Boolean).join(" ") ||
                        m.path}
                    </td>
                    <td>
                      <span
                        className="v4-status-pill"
                        data-tone={m.state === "connected" ? "ok" : "warn"}
                      >
                        {m.state || "unknown"}
                      </span>
                    </td>
                    <td>{m.operator || "—"}</td>
                    <td>{m.technology || "—"}</td>
                    <td>
                      {typeof m.signalPercent === "number"
                        ? `${m.signalPercent}%`
                        : "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    );
  };

  return (
    <V4PageFrame page={page} locale={locale}>
      <div className="v4-page-section">
        {!status ? (
          <div className="v4-card">
            <p className="v4-mute">{v4t(locale, "sys.loading")}</p>
          </div>
        ) : !status.supported ? (
          <div className="v4-banner" data-kind="warn">
            <strong>{v4t(locale, "cellular.unsupported")}</strong>{" "}
            {status.reason || "—"}
          </div>
        ) : (
          <>
            <div className="v4-grid-2">
              <article className="v4-stat" data-featured="true">
                <div className="v4-stat-chart-head">
                  <span className="v4-stat-label">
                    {v4t(locale, "cellular.stateLabel")}
                  </span>
                  <span className="v4-pill" data-kind={stateTone(status.state)}>
                    {status.state || "idle"}
                  </span>
                </div>
                <div className="v4-stat-value">
                  {status.modem?.model || status.modem?.manufacturer || "—"}
                </div>
                <div className="v4-stat-foot">
                  {status.operator || "—"} · {status.technology || "—"}
                  {typeof status.signalPercent === "number"
                    ? ` · ${status.signalPercent}%`
                    : ""}
                </div>
                {status.bearer?.connected && (
                  <p className="v4-mono" style={{ marginTop: 8 }}>
                    {status.bearer.interface || status.interface || "—"}
                    {(status.bearer.ipv4 ?? []).length > 0
                      ? " · " + status.bearer.ipv4?.join(", ")
                      : ""}
                    {status.bearer.gateway
                      ? " · gw " + status.bearer.gateway
                      : ""}
                    {(status.bearer.dns ?? []).length > 0
                      ? " · dns " + status.bearer.dns?.join(", ")
                      : ""}
                  </p>
                )}
              </article>
              <article className="v4-stat" data-featured="true">
                <div className="v4-stat-chart-head">
                  <span className="v4-stat-label">
                    {v4t(locale, "cellular.simLabel")}
                  </span>
                  {simBadge()}
                </div>
                <div className="v4-stat-value">{status.interface || "—"}</div>
                <div className="v4-stat-foot">
                  {status.activeProfile
                    ? `${v4t(locale, "cellular.activeProfile")}: ${status.activeProfile}`
                    : v4t(locale, "cellular.noActiveProfile")}
                </div>
                {status.sim?.state === "pin-locked" && (
                  <div className="v4-row" style={{ marginTop: 8 }}>
                    <input
                      className="v1-input v1-mono"
                      type="password"
                      style={{ maxWidth: 140 }}
                      inputMode="numeric"
                      maxLength={8}
                      placeholder={v4t(locale, "cellular.simPinPlaceholder")}
                      aria-label={v4t(locale, "cellular.simPinPlaceholder")}
                      value={simPinValue}
                      data-testid="sim-pin-input"
                      onChange={(e) => setSimPinValue(e.target.value)}
                    />
                    <button
                      type="button"
                      className="v4-btn"
                      data-testid="sim-pin-unlock"
                      disabled={busy !== "" || !/^\d{4,8}$/.test(simPinValue)}
                      onClick={() => void unlockPin()}
                    >
                      {v4t(locale, "cellular.simPinUnlock")}
                    </button>
                  </div>
                )}
                {status.sim?.state === "puk-locked" && (
                  <div className="v4-row" style={{ marginTop: 8 }}>
                    <input
                      className="v1-input v1-mono"
                      type="password"
                      style={{ maxWidth: 140 }}
                      inputMode="numeric"
                      maxLength={10}
                      placeholder={v4t(locale, "cellular.simPukPlaceholder")}
                      aria-label={v4t(locale, "cellular.simPukPlaceholder")}
                      value={simPukValue}
                      data-testid="sim-puk-input"
                      onChange={(e) => setSimPukValue(e.target.value)}
                    />
                    <input
                      className="v1-input v1-mono"
                      type="password"
                      style={{ maxWidth: 140 }}
                      inputMode="numeric"
                      maxLength={8}
                      placeholder={v4t(locale, "cellular.simNewPinPlaceholder")}
                      aria-label={v4t(locale, "cellular.simNewPinPlaceholder")}
                      value={simNewPinValue}
                      data-testid="sim-newpin-input"
                      onChange={(e) => setSimNewPinValue(e.target.value)}
                    />
                    <button
                      type="button"
                      className="v4-btn"
                      data-testid="sim-puk-unlock"
                      disabled={
                        busy !== "" ||
                        !/^\d{4,10}$/.test(simPukValue) ||
                        !/^\d{4,8}$/.test(simNewPinValue)
                      }
                      onClick={() => void unlockPuk()}
                    >
                      {v4t(locale, "cellular.simPukUnlock")}
                    </button>
                  </div>
                )}
              </article>
            </div>

            {status.sim?.state === "pin-locked" ||
            status.sim?.state === "puk-locked" ? (
              <div className="v4-banner" data-kind="warn" role="alert">
                <strong>{status.sim?.state}</strong> {status.sim?.reason}
              </div>
            ) : null}
            {status.lastError ? (
              <div className="v4-banner" data-kind="bad" role="alert">
                {status.lastError}
              </div>
            ) : null}
            {typeof status.retryAttempt === "number" &&
            status.retryAttempt > 0 ? (
              <div className="v4-banner" data-kind="warn">
                {v4t(locale, "cellular.retryInfo")} #{status.retryAttempt}
                {status.nextRetryIn
                  ? ` · ${v4t(locale, "cellular.retryIn")} ${status.nextRetryIn}`
                  : ""}
              </div>
            ) : null}
          </>
        )}

        {note ? (
          <div className="v4-banner" data-kind={note.tone} role="status">
            {note.text}
          </div>
        ) : null}

        {status?.supported ? (
          <div className="v4-card">
            <div className="card-head">
              <h3>{v4t(locale, "cellular.planTitle")}</h3>
              <span className="meta">{plan?.profiles.length ?? 0}</span>
            </div>
            {!plan || plan.profiles.length === 0 ? (
              <p className="v4-mute">{v4t(locale, "cellular.planEmpty")}</p>
            ) : (
              <div className="v4-table-wrap">
                <table className="v4-table">
                  <thead>
                    <tr>
                      <th>{v4t(locale, "cellular.colName")}</th>
                      <th>APN</th>
                      <th>IP</th>
                      <th>{v4t(locale, "cellular.colRoaming")}</th>
                      <th>{v4t(locale, "cellular.colMetered")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {plan.profiles.map((p) => (
                      <tr
                        key={p.id}
                        data-active={p.id === plan.activeProfile || undefined}
                      >
                        <td>
                          {p.name} <span className="v1-mono">({p.id})</span>
                        </td>
                        <td className="v4-mono">{p.apn}</td>
                        <td>{p.ipType}</td>
                        <td>
                          {v4t(
                            locale,
                            p.allowRoaming ? "cellular.yes" : "cellular.no",
                          )}
                        </td>
                        <td>
                          {v4t(
                            locale,
                            p.metered ? "cellular.yes" : "cellular.no",
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <div className="v4-row" style={{ marginTop: 12 }}>
              {!editing && (
                <button
                  type="button"
                  className="button"
                  disabled={busy !== "" || status.planEditable !== true}
                  onClick={() => setEditing(true)}
                >
                  {v4t(locale, "cellular.editPlan")}
                </button>
              )}
              {status.state === "connected" ? (
                <button
                  type="button"
                  className="button"
                  disabled={busy !== "" || status.controlAvailable !== true}
                  onClick={disconnect}
                >
                  {busy === "disconnect"
                    ? v4t(locale, "cellular.disconnecting")
                    : v4t(locale, "cellular.disconnect")}
                </button>
              ) : (
                <button
                  type="button"
                  className="button button-primary"
                  disabled={
                    busy !== "" ||
                    status.controlAvailable !== true ||
                    !plan?.activeProfile ||
                    status.sim?.state === "pin-locked" ||
                    status.sim?.state === "puk-locked"
                  }
                  title={
                    status.sim?.state === "pin-locked" ||
                    status.sim?.state === "puk-locked"
                      ? status.sim?.reason
                      : undefined
                  }
                  onClick={connect}
                >
                  {busy === "connect"
                    ? v4t(locale, "cellular.connecting")
                    : v4t(locale, "cellular.connect")}
                </button>
              )}
            </div>
          </div>
        ) : null}

        {status?.transaction?.phase === "awaiting-confirmation" && (
          <div className="v4-banner" data-kind="warn" role="alert">
            <strong>{v4t(locale, "cellular.txPendingTitle")}</strong>{" "}
            {v4t(locale, "cellular.txPendingBody")}
            {status.confirmWindow ? ` (${status.confirmWindow}s)` : ""}
            <div className="v4-row" style={{ marginTop: 8 }}>
              <button
                type="button"
                className="button button-primary"
                disabled={busy !== ""}
                onClick={() => txControl(true)}
              >
                {v4t(locale, "cellular.txConfirm")}
              </button>
              <button
                type="button"
                className="button"
                disabled={busy !== ""}
                onClick={() => txControl(false)}
              >
                {v4t(locale, "cellular.txRollback")}
              </button>
            </div>
          </div>
        )}
        {status?.transaction?.phase === "failed" && (
          <div className="v4-banner" data-kind="bad" role="alert">
            {v4t(locale, "cellular.txFailed")}
          </div>
        )}
        {status?.desired === "disconnected" && status.state === "connected" && (
          <div className="v4-banner" data-kind="warn" role="status">
            {v4t(locale, "cellular.desiredDisconnected")}
          </div>
        )}

        {status?.controlAvailable !== true && (
          <div className="v4-banner" data-kind="warn" role="status">
            {v4t(locale, "cellular.safeApplyUnavailable")}
          </div>
        )}

        {editing && status?.supported ? (
          <div className="v4-card">
            <div className="card-head">
              <h3>{v4t(locale, "cellular.editTitle")}</h3>
            </div>
            <div className="v4-form-row">
              <label htmlFor="cell-apn">APN</label>
              <input
                id="cell-apn"
                type="text"
                value={form.apn}
                placeholder="internet"
                onChange={(e) => setForm({ ...form, apn: e.target.value })}
              />
            </div>
            <div className="v4-form-row">
              <label htmlFor="cell-iptype">IP</label>
              <select
                id="cell-iptype"
                value={form.ipType}
                onChange={(e) => setForm({ ...form, ipType: e.target.value })}
              >
                <option value="ipv4">IPv4</option>
                <option value="ipv6">IPv6</option>
                <option value="ipv4v6">IPv4+IPv6</option>
              </select>
            </div>
            <div className="v4-form-row">
              <label htmlFor="cell-roaming">
                {v4t(locale, "cellular.colRoaming")}
              </label>
              <select
                id="cell-roaming"
                value={form.allowRoaming ? "yes" : "no"}
                onChange={(e) =>
                  setForm({
                    ...form,
                    allowRoaming: e.target.value === "yes",
                  })
                }
              >
                <option value="no">{v4t(locale, "cellular.no")}</option>
                <option value="yes">{v4t(locale, "cellular.yes")}</option>
              </select>
            </div>
            <p className="v4-mute" style={{ marginTop: 8 }}>
              {v4t(locale, "cellular.noPinHint")}
            </p>
            <div className="v4-row">
              <button
                type="button"
                className="button button-primary"
                disabled={busy !== "" || form.apn.length === 0}
                onClick={savePlan}
              >
                {v4t(locale, "cellular.savePlan")}
              </button>
              <button
                type="button"
                className="button"
                onClick={() => setEditing(false)}
              >
                {v4t(locale, "cellular.cancelEdit")}
              </button>
            </div>
          </div>
        ) : null}
      </div>
      {inventoryBlock()}
    </V4PageFrame>
  );
}
