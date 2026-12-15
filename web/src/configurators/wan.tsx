/**
 * DuckOS V1 — WAN area configurators (P017–P021).
 *
 * P017 WAN Connections and P019 Multi-WAN/Failover are wired to
 * /api/v1/multiwan and /api/v1/overview.interfaces. P018, P020, P021
 * render typed stubs that explain exactly what API surface they need.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { UnsupportedFeature } from "../components/UnsupportedFeature";
import {
  applyWanProvider,
  diagnoseWanProvider,
  fetchWanStatus,
  listWanProviders,
  removeWanProvider,
  stageWanProvider,
  wanTxControl,
  type WanDiagnosticsDoc,
  type WanObservation,
  type WanProvider,
  type WanProvidersDoc,
  type WanStatusDoc,
} from "../api";
import type { Overview } from "../../../shared/api/types";

interface Uplink {
  name: string;
  type?: string;
  ipv4?: string;
  gateway?: string;
  state?: string;
  role?: string;
  health?: string;
}

function asUplink(obj: Record<string, unknown>): Uplink {
  return {
    name: String(obj.name ?? obj.iface ?? obj.interface ?? "—"),
    type: obj.type ? String(obj.type) : undefined,
    ipv4: obj.ipv4 ? String(obj.ipv4) : undefined,
    gateway: obj.gateway ? String(obj.gateway) : undefined,
    state: obj.state ? String(obj.state) : undefined,
    role: obj.role ? String(obj.role) : "primary",
    health: obj.health ? String(obj.health) : undefined,
  };
}

/* — P017 WAN Connections — */
export function WanConnectionsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [overview, setOverview] = useState<FetchResult<Overview> | null>(null);
  const [multiwan, setMultiwan] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchOverview({ signal: ctl.signal }).then(setOverview);
    client
      .fetchMultiwan({ signal: ctl.signal, fallbackToMissing: true })
      .then(setMultiwan);
    return () => ctl.abort();
  }, [client]);

  if (!overview) {
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  }
  if (!overview.ok) {
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={overview.reason === "missing" ? "missing-contract" : "error"}
          body={overview.message}
        />
      </PageFrame>
    );
  }

  const uplinks = multiwan?.ok
    ? (
        (multiwan.data as { uplinks?: Array<Record<string, unknown>> })
          .uplinks ?? []
      ).map(asUplink)
    : [];
  const defaultRoute = overview.data.routes.find(
    (r) => r.destination === "default" || r.destination === "0.0.0.0/0",
  );

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          {
            key: "uplinks",
            value: uplinks.length || "—",
            observed: multiwan?.ok ? undefined : "via /overview",
          },
          { key: "default gateway", value: defaultRoute?.gateway ?? "—" },
          { key: "default route device", value: defaultRoute?.device ?? "—" },
        ]}
        observedAt={overview.data.observedAt}
      />
      <WanProvidersSection bundle={bundle} client={client} />
      <DataTable<Uplink>
        rows={uplinks}
        rowKey={(u) => u.name}
        pageSize={20}
        initialSort={{ key: "name", direction: "asc" }}
        emptyState={
          multiwan?.ok
            ? "No uplinks configured."
            : "/api/v1/multiwan is not exposed — falling back to /overview.interfaces."
        }
        columns={[
          {
            key: "name",
            label: "Interface",
            render: (u) => <strong>{u.name}</strong>,
          },
          { key: "type", label: "Type", render: (u) => u.type ?? "—" },
          {
            key: "role",
            label: "Role",
            render: (u) => (
              <span className="v1-pill">{u.role ?? "primary"}</span>
            ),
          },
          {
            key: "ipv4",
            label: "IPv4",
            mono: true,
            render: (u) => u.ipv4 ?? "—",
          },
          {
            key: "gateway",
            label: "Gateway",
            mono: true,
            render: (u) => u.gateway ?? "—",
          },
          {
            key: "state",
            label: "State",
            render: (u) => (
              <span
                className="v1-pill"
                data-state={
                  (u.state ?? "").toLowerCase() === "up"
                    ? "good"
                    : (u.state ?? "").toLowerCase() === "down"
                      ? "bad"
                      : "unknown"
                }
              >
                {u.state ?? "—"}
              </span>
            ),
          },
          {
            key: "health",
            label: "Health",
            render: (u) => u.health ?? "—",
          },
        ]}
      />
    </PageFrame>
  );
}

/* — P019 Multi-WAN / Failover — */
export function MultiwanPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchMultiwan({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
  }, [client]);

  if (!result) {
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  }
  if (!result.ok) {
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={result.reason === "missing" ? "missing-contract" : "error"}
          body={result.message}
        />
      </PageFrame>
    );
  }

  const data = result.data as {
    uplinks?: Array<Record<string, unknown>>;
    active?: string;
    mode?: string;
  };
  const uplinks = (data.uplinks ?? []).map(asUplink);

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Failover state"
        rows={[
          { key: "active uplink", value: data.active ?? "—" },
          { key: "mode", value: data.mode ?? "—" },
          { key: "uplinks", value: uplinks.length },
        ]}
      />
      <p className="v1-mute v1-fs-sm">
        The active uplink is per the most recent probe. Edit endpoints for
        failover order and policy rules are part of the design and tracked under
        docs/ui/BACKEND_INTEGRATION_GAPS.md.
      </p>
      <DataTable<Uplink>
        rows={uplinks}
        rowKey={(u) => u.name}
        pageSize={20}
        initialSort={{ key: "name", direction: "asc" }}
        emptyState="No uplinks configured."
        columns={[
          {
            key: "name",
            label: "Interface",
            render: (u) => <strong>{u.name}</strong>,
          },
          { key: "role", label: "Role", render: (u) => u.role ?? "primary" },
          {
            key: "state",
            label: "State",
            render: (u) => (
              <span
                className="v1-pill"
                data-state={
                  u.state?.toLowerCase() === "active"
                    ? "good"
                    : u.state?.toLowerCase() === "failed"
                      ? "bad"
                      : "warn"
                }
              >
                {u.state ?? "unknown"}
              </span>
            ),
          },
          { key: "health", label: "Health", render: (u) => u.health ?? "—" },
        ]}
      />
    </PageFrame>
  );
}

/* — P018/P020/P021 stubs — typed contract-gap pages — */ export const WanSubareaSpecs: Record<
  string,
  {
    columns: ReadonlyArray<{
      key: string;
      label: string;
      description?: string;
    }>;
    endpoint: string;
  }
> = {
  P018: {
    endpoint: "/api/v1/wan/modems",
    columns: [
      { key: "modem", label: "Modem" },
      { key: "signal", label: "Signal" },
      { key: "sim", label: "SIM" },
      { key: "apn", label: "APN" },
    ],
  },
  P020: {
    endpoint: "/api/v1/multiwan/path",
    columns: [
      { key: "target", label: "Target" },
      { key: "latency", label: "Latency" },
      { key: "loss", label: "Loss" },
      { key: "jitter", label: "Jitter" },
      { key: "mos", label: "MOS" },
    ],
  },
  P021: {
    endpoint: "/api/v1/wan/ddns",
    columns: [
      { key: "provider", label: "Provider" },
      { key: "hostname", label: "Hostname" },
      { key: "last_update", label: "Last update" },
      { key: "result", label: "Result" },
    ],
  },
};

export function WanSubareaStub({
  page,
  bundle,
  spec,
}: {
  page: PageMeta;
  bundle: Messages;
  spec: {
    columns: ReadonlyArray<{
      key: string;
      label: string;
      description?: string;
    }>;
    endpoint: string;
  };
}) {
  return (
    <UnsupportedFeature
      page={page}
      bundle={bundle}
      contract={spec.endpoint}
      blocker="This WAN area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}

/* — WAN providers: PPPoE / plain L2TP configuration, Safe Apply and
     dialer diagnostics (beta.4 network core). Passwords are one-shot:
     they are sealed into the agent vault and never rendered back. — */
interface WanDraft {
  id: string;
  mode: "pppoe" | "l2tp";
  link: string;
  username: string;
  password: string;
  server: string;
  serviceName: string;
  acName: string;
  mtu: string;
  mru: string;
  keepalive: string;
  mssClamp: boolean;
}

const EMPTY_DRAFT: WanDraft = {
  id: "",
  mode: "pppoe",
  link: "",
  username: "",
  password: "",
  server: "",
  serviceName: "",
  acName: "",
  mtu: "1492",
  mru: "",
  keepalive: "",
  mssClamp: true,
};

const ID_PATTERN = /^[a-z0-9][a-z0-9._:-]{0,63}$/;

export function WanProvidersSection({
  bundle,
  client,
}: {
  bundle: Messages;
  client: APIClient;
}) {
  const t = bundle.wanTunnels;
  const [doc, setDoc] = useState<WanProvidersDoc | null>(null);
  const [status, setStatus] = useState<WanStatusDoc | null>(null);
  const [draft, setDraft] = useState<WanDraft>({ ...EMPTY_DRAFT });
  const [diag, setDiag] = useState<WanDiagnosticsDoc | null>(null);
  const [txId, setTxId] = useState("");
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");

  const refresh = async () => {
    try {
      const [providers, st] = await Promise.all([
        listWanProviders(client.token(), new AbortController().signal),
        fetchWanStatus(client.token(), new AbortController().signal),
      ]);
      setDoc(providers);
      setStatus(st);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "load failed");
    }
  };
  useEffect(() => {
    void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  const set = (k: keyof WanDraft, v: string | boolean) =>
    setDraft((d) => ({ ...d, [k]: v }));
  const field = (label: string, node: React.ReactNode, hint?: string) => (
    <div className="v4-form-row">
      <label>{label}</label>
      <div>
        {node}
        {hint && (
          <div className="v1-mute v1-fs-sm" style={{ marginTop: 4 }}>
            {hint}
          </div>
        )}
      </div>
    </div>
  );

  async function onStage() {
    setErr("");
    setNote("");
    if (!ID_PATTERN.test(draft.id)) {
      setErr(t.idPattern);
      return;
    }
    if (!draft.link) {
      setErr(t.linkRequired);
      return;
    }
    if (!draft.username) {
      setErr(t.userRequired);
      return;
    }
    if (draft.mode === "l2tp" && !draft.server) {
      setErr(t.serverRequired);
      return;
    }
    const existing = doc?.providers.find((p) => p.id === draft.id);
    if (!draft.password && !existing) {
      setErr(t.passwordRequired);
      return;
    }
    const provider: WanProvider = {
      id: draft.id,
      name: draft.id,
      link: draft.link,
      mode: draft.mode,
      enabled: true,
      mac: { source: "hardware" },
      mtu: {
        mtu: draft.mtu ? Number(draft.mtu) : undefined,
        mru: draft.mru ? Number(draft.mru) : undefined,
        mssClamp: draft.mssClamp,
      },
    };
    if (draft.mode === "pppoe") {
      provider.pppoe = {
        username: draft.username,
        passwordRef: existing?.pppoe?.passwordRef ?? "pending",
        serviceName: draft.serviceName || undefined,
        acName: draft.acName || undefined,
        keepalive: draft.keepalive ? Number(draft.keepalive) : undefined,
      };
    } else {
      provider.l2tp = {
        server: draft.server,
        username: draft.username,
        passwordRef: existing?.l2tp?.passwordRef ?? "pending",
        keepalive: draft.keepalive ? Number(draft.keepalive) : undefined,
      };
    }
    try {
      await stageWanProvider(
        client.token(),
        provider,
        draft.password,
        new AbortController().signal,
      );
      setNote(t.stageOk);
      setDraft({ ...EMPTY_DRAFT });
      await refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "stage failed");
    }
  }

  async function onApply(id: string) {
    setErr("");
    setNote("");
    setTxId("");
    try {
      const res = await applyWanProvider(
        client.token(),
        id,
        new AbortController().signal,
      );
      setTxId(res.transactionId ?? "");
      setNote(t.applyOk + " " + t.applyWarning);
      await refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "apply failed");
    }
  }

  async function onRemove(id: string) {
    setErr("");
    setNote("");
    try {
      await removeWanProvider(client.token(), id, new AbortController().signal);
      await refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "remove failed");
    }
  }

  async function onDiagnose(id: string) {
    setErr("");
    setNote("");
    try {
      setDiag(
        await diagnoseWanProvider(
          client.token(),
          id,
          new AbortController().signal,
        ),
      );
    } catch (e) {
      setErr(e instanceof Error ? e.message : "diagnostics failed");
    }
  }

  const providers = doc?.providers ?? [];
  const observationByLink = new Map<string, WanObservation>();
  for (const o of status?.observations ?? []) {
    observationByLink.set(o.link, o);
  }

  return (
    <div className="v1-card">
      <div className="card-head">
        <h3>{t.title}</h3>
        {txId && (
          <span className="v1-pill" data-state="warn">
            {t.transaction} {txId.slice(0, 8)}
          </span>
        )}
      </div>
      <p className="v1-mute">{t.description}</p>
      <p className="v1-mute v1-fs-sm">{t.ipsecUnsupported}</p>
      {txId && (
        <div className="v1-row" style={{ marginBottom: "var(--v1-s2)" }}>
          <button
            type="button"
            className="v1-button"
            onClick={() => {
              void wanTxControl(
                client.token(),
                "confirm",
                txId,
                new AbortController().signal,
              ).then(refresh);
            }}
          >
            {t.confirm}
          </button>
          <button
            type="button"
            onClick={() => {
              void wanTxControl(
                client.token(),
                "rollback",
                txId,
                new AbortController().signal,
              ).then(refresh);
            }}
          >
            {t.rollback}
          </button>
        </div>
      )}
      {err && (
        <p className="v1-mute" style={{ color: "var(--v1-danger, #b00)" }}>
          {err}
        </p>
      )}
      {note && <p className="v1-mute">{note}</p>}
      <table className="v1-table">
        <thead>
          <tr>
            <th>id</th>
            <th>{t.mode}</th>
            <th>{t.link}</th>
            <th>{t.username}</th>
            <th>{t.mtu}</th>
            <th>IPv4</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {providers.length === 0 ? (
            <tr>
              <td colSpan={7}>{t.noProviders}</td>
            </tr>
          ) : (
            providers.map((p) => {
              const obs = observationByLink.get(p.link);
              const user =
                p.mode === "pppoe"
                  ? p.pppoe?.username
                  : p.mode === "l2tp"
                    ? p.l2tp?.username
                    : undefined;
              return (
                <tr key={p.id}>
                  <td>
                    <strong>{p.id}</strong>{" "}
                    <span className="v1-pill">{t.staged}</span>
                  </td>
                  <td>{p.mode}</td>
                  <td>
                    {p.link}
                    {p.mode === "l2tp" && p.l2tp ? ` → ${p.l2tp.server}` : ""}
                  </td>
                  <td>{user ?? "—"}</td>
                  <td>{p.mtu?.mtu ?? "—"}</td>
                  <td>{obs?.ipv4?.[0] ?? "—"}</td>
                  <td>
                    <div className="v1-row">
                      <button type="button" onClick={() => void onApply(p.id)}>
                        {t.apply}
                      </button>
                      <button
                        type="button"
                        onClick={() => void onDiagnose(p.id)}
                      >
                        {t.diagnose}
                      </button>
                      <button type="button" onClick={() => void onRemove(p.id)}>
                        {t.remove}
                      </button>
                    </div>
                  </td>
                </tr>
              );
            })
          )}
        </tbody>
      </table>
      {diag && (
        <RuntimeEvidencePanel
          title={`${t.diagnose}: ${diag.provider.id}`}
          rows={[
            ...(diag.device ? [{ key: t.device, value: diag.device }] : []),
            ...Object.entries(diag.units ?? {}).map(([u, s]) => ({
              key: `${t.units}: ${u}`,
              value: s,
            })),
            ...(diag.observation?.ipv4?.length
              ? [{ key: "IPv4", value: diag.observation.ipv4.join(", ") }]
              : []),
            ...(diag.observation?.defaultRouteV4
              ? [
                  {
                    key: t.observation,
                    value: diag.observation.defaultRouteV4,
                  },
                ]
              : []),
          ]}
          observedAt={diag.observedAt}
        />
      )}
      <h4>{t.addProvider}</h4>
      {field(
        t.mode,
        <select
          value={draft.mode}
          onChange={(e) => set("mode", e.target.value as WanDraft["mode"])}
        >
          <option value="pppoe">{t.pppoe}</option>
          <option value="l2tp">{t.l2tp}</option>
        </select>,
      )}
      {field(
        "id",
        <input
          value={draft.id}
          onChange={(e) => set("id", e.target.value)}
          placeholder="wan1"
        />,
      )}
      {field(
        t.link,
        <input
          value={draft.link}
          onChange={(e) => set("link", e.target.value)}
          placeholder="eth1"
        />,
      )}
      {field(
        t.username,
        <input
          value={draft.username}
          onChange={(e) => set("username", e.target.value)}
        />,
      )}
      {field(
        t.password,
        <input
          type="password"
          value={draft.password}
          onChange={(e) => set("password", e.target.value)}
          autoComplete="new-password"
        />,
        draft.password === "" ? t.passwordKeep : undefined,
      )}
      {draft.mode === "l2tp" &&
        field(
          t.server,
          <input
            value={draft.server}
            onChange={(e) => set("server", e.target.value)}
          />,
        )}
      {draft.mode === "pppoe" &&
        field(
          t.serviceName,
          <input
            value={draft.serviceName}
            onChange={(e) => set("serviceName", e.target.value)}
          />,
        )}
      {draft.mode === "pppoe" &&
        field(
          t.acName,
          <input
            value={draft.acName}
            onChange={(e) => set("acName", e.target.value)}
          />,
        )}
      {field(
        t.mtu,
        <input
          value={draft.mtu}
          onChange={(e) => set("mtu", e.target.value)}
        />,
      )}
      {field(
        t.mru,
        <input
          value={draft.mru}
          onChange={(e) => set("mru", e.target.value)}
        />,
      )}
      {field(
        t.keepalive,
        <input
          value={draft.keepalive}
          onChange={(e) => set("keepalive", e.target.value)}
        />,
      )}
      {field(
        t.mssClamp,
        <input
          type="checkbox"
          checked={draft.mssClamp}
          onChange={(e) => set("mssClamp", e.target.checked)}
        />,
      )}
      <div className="v1-row">
        <button
          type="button"
          className="v1-button"
          onClick={() => void onStage()}
        >
          {t.stage}
        </button>
      </div>
      <p className="v1-mute v1-fs-sm">{t.applyWarning}</p>
    </div>
  );
}
