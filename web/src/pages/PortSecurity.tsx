/**
 * DuckOS V1 — Port Security and Snooping (P012) page.
 *
 * The privileged duck-link-launcher applies the kernel's real
 * bridge-port restriction surface: locked + MAB flags (no new MAC
 * learning beyond the static allow-list), learning, unicast flood,
 * isolated and BPDU-guard flags, plus static FDB allow-entries.
 * The desired state lives in the agent's 0600 journal and is
 * reconciled on apply and on agent restart. Live evidence comes
 * from `bridge -j -d link` through the launcher.
 *
 * Honest scope: the DHCP snooping binding table is served by the
 * dnsmasq snoop surfaces and ARP-spoofing drop rules live in the
 * nftables firewall surface — this page states that instead of
 * claiming DAI enforcement.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface PortFact {
  name: string;
  unicastFlood?: string;
  multicastFlood?: string;
  operState?: string;
}
interface BridgeFact {
  name: string;
  members: string[];
  vlanFiltering: boolean;
  ports?: PortFact[];
}
interface FDBEntry {
  iface: string;
  mac: string;
}
interface LinkFacts {
  bridges: BridgeFact[];
}
interface LinkTools {
  fdb: FDBEntry[];
}

interface PortSecurityEntry {
  port: string;
  flags: Record<string, string>;
  allowedMacs?: string[];
}
interface PortSecurityEvidence {
  port: string;
  master?: string;
  state?: string;
  locked: boolean;
  mab: boolean;
  learning: boolean;
  flood: boolean;
  isolated: boolean;
  guard: boolean;
}
interface PortFDBEntry {
  port: string;
  mac: string;
}
interface PortSecurityStatus {
  schemaVersion: number;
  desired: PortSecurityEntry[];
  evidence?: PortSecurityEvidence[];
  fdb?: PortFDBEntry[];
  launcherAvailable: boolean;
  reason?: string;
  lastApply?: string;
}

const macPattern = /^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$/;
const managedFlags = [
  "locked",
  "mab",
  "learning",
  "unicast_flood",
  "isolated",
  "guard",
] as const;

export function PortSecurityPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [facts, setFacts] = useState<FetchResult<unknown> | null>(null);
  const [tools, setTools] = useState<FetchResult<unknown> | null>(null);
  const [status, setStatus] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const [form, setForm] = useState({
    port: "",
    macs: "",
  });
  const [flagValues, setFlagValues] = useState<Record<string, boolean>>({
    locked: true,
    mab: false,
    learning: false,
    unicast_flood: false,
    isolated: false,
    guard: false,
  });

  const load = (signal?: AbortSignal) => {
    client.fetchLinkFacts({ signal }).then(setFacts);
    client.fetchLinkTools({ signal }).then(setTools);
    client.fetchPortSecurity({ signal }).then(setStatus);
  };
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!facts || !tools || !status)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!facts.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={facts.reason === "missing" ? "missing-contract" : "error"}
          body={facts.message}
        />
      </PageFrame>
    );

  const lf = (facts.data ?? {}) as LinkFacts;
  const bridges = lf.bridges ?? [];
  const fdb = ((tools.ok ? tools.data : null) as LinkTools)?.fdb ?? [];
  const macCount = new Map<string, number>();
  for (const e of fdb) macCount.set(e.iface, (macCount.get(e.iface) ?? 0) + 1);

  const st = status.ok ? ((status.data ?? {}) as PortSecurityStatus) : null;
  const desired = st?.desired ?? [];
  const evidence = st?.evidence ?? [];

  const macs = form.macs
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  const formValid =
    /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$/.test(form.port.trim()) &&
    macs.every((m) => macPattern.test(m)) &&
    managedFlags.some((f) => flagValues[f]);

  const saveEntry = async () => {
    setBusy(true);
    setNote(null);
    const flags: Record<string, string> = {};
    for (const f of managedFlags) flags[f] = flagValues[f] ? "on" : "off";
    const res = await client.putPortSecurityEntry({
      port: form.port.trim(),
      flags,
      allowedMacs: macs.map((m) => m.toLowerCase()),
    });
    setBusy(false);
    setNote(
      res.ok
        ? {
            tone: "ok",
            text: "Port entry stored in the desired-state journal.",
          }
        : { tone: "bad", text: `Refused: ${res.message}` },
    );
    setForm({ port: "", macs: "" });
    load();
  };

  const applyNow = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.applyPortSecurity();
    setBusy(false);
    if (res.ok) {
      setNote({
        tone: "ok",
        text: "Desired state reconciled onto the live bridge.",
      });
    } else {
      setNote({ tone: "bad", text: `Apply failed: ${res.message}` });
    }
    load();
  };

  const removeEntry = async (port: string) => {
    setBusy(true);
    const res = await client.deletePortSecurityEntry(port);
    setBusy(false);
    setNote(
      res.ok
        ? { tone: "ok", text: `Port ${port} removed from the journal.` }
        : { tone: "bad", text: `Refused: ${res.message}` },
    );
    load();
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      {note && (
        <div
          className="v1-banner"
          data-state={note.tone === "ok" ? "good" : note.tone}
          role="status"
        >
          {note.text}
        </div>
      )}
      {st && !st.launcherAvailable && (
        <div className="v1-banner" data-state="warn" role="alert">
          Privileged bridge-port launcher is unavailable: the desired state
          below is served from the journal and every apply is refused until the
          launcher returns.
        </div>
      )}
      <div className="v1-banner" data-state="warn" role="alert">
        The DHCP snooping binding table is served by the dnsmasq snoop surface
        and ARP-spoofing (DAI) drop rules live in the nftables firewall surface
        — this page does not claim them. The kernel restriction surface it does
        own: locked/MAB port flags, the static FDB allow-list, learning, flood,
        isolation and BPDU guard per bridge port.
      </div>

      <RuntimeEvidencePanel
        rows={[
          { key: "bridges", value: bridges.length },
          {
            key: "isolated ports (flood off)",
            value: bridges
              .flatMap((b) => b.ports ?? [])
              .filter((p) => p.unicastFlood === "0").length,
          },
          { key: "desired entries", value: desired.length },
        ]}
      />

      {st && st.lastApply && st.lastApply !== "applied" && (
        <div className="v1-banner" data-state="warn" role="status">
          Last reconcile note: {st.lastApply}
        </div>
      )}

      {bridges.length > 0 &&
        bridges.map((b) => (
          <div key={b.name} className="v1-card" style={{ marginBottom: 12 }}>
            <div className="card-head">
              <h3>
                {b.name}{" "}
                <span
                  className="v1-pill"
                  data-state={b.vlanFiltering ? "good" : "muted"}
                >
                  VLAN filter {b.vlanFiltering ? "on" : "off"}
                </span>
              </h3>
            </div>
            <div className="v1-tablewrap">
              <table className="v1-table">
                <thead>
                  <tr>
                    <th>Port</th>
                    <th>Locked</th>
                    <th>MAB</th>
                    <th>Learning</th>
                    <th>Flood</th>
                    <th>Guard</th>
                    <th>Learned MACs</th>
                  </tr>
                </thead>
                <tbody>
                  {(b.ports ?? []).map((p) => {
                    const ev = evidence.find((e) => e.port === p.name);
                    return (
                      <tr key={p.name} data-testid={`ps-${b.name}-${p.name}`}>
                        <td className="v1-mono">{p.name}</td>
                        <td>
                          <span
                            className="v1-pill"
                            data-state={
                              ev ? (ev.locked ? "good" : "muted") : "muted"
                            }
                          >
                            {ev ? (ev.locked ? "locked" : "open") : "—"}
                          </span>
                        </td>
                        <td className="v1-mono">
                          {ev ? (ev.mab ? "on" : "off") : "—"}
                        </td>
                        <td className="v1-mono">
                          {ev ? (ev.learning ? "on" : "off") : "—"}
                        </td>
                        <td className="v1-mono">
                          {ev
                            ? ev.flood
                              ? "on"
                              : "off"
                            : (p.unicastFlood ?? "—")}
                        </td>
                        <td className="v1-mono">
                          {ev ? (ev.guard ? "on" : "off") : "—"}
                        </td>
                        <td
                          className="v1-mono"
                          data-testid={`ps-macs-${p.name}`}
                        >
                          {macCount.get(p.name) ?? 0}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
        ))}

      <h3 style={{ margin: "18px 0 8px" }}>Desired port entries</h3>
      {desired.length === 0 ? (
        <p className="v1-mute">
          No desired entries — all ports run kernel defaults.
        </p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Port</th>
                <th>Flags</th>
                <th>Allowed MACs</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {desired.map((e) => (
                <tr key={e.port} data-testid={`ps-desired-${e.port}`}>
                  <td className="v1-mono">{e.port}</td>
                  <td className="v1-mono">
                    {Object.entries(e.flags)
                      .filter(([, v]) => v === "on")
                      .map(([k]) => k)
                      .join(", ") || "none"}
                  </td>
                  <td className="v1-mono">
                    {(e.allowedMacs ?? []).join(", ") || "—"}
                  </td>
                  <td>
                    <button
                      type="button"
                      className="button"
                      disabled={busy}
                      onClick={() => void removeEntry(e.port)}
                    >
                      Remove
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Add port entry</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 180 }}
          placeholder="Port (e.g. lan0)"
          aria-label="Port"
          value={form.port}
          onChange={(e) => setForm({ ...form, port: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 340 }}
          placeholder="Allowed MACs (02:11:22:33:44:55, …)"
          aria-label="Allowed MACs"
          value={form.macs}
          onChange={(e) => setForm({ ...form, macs: e.target.value })}
        />
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        {managedFlags.map((f) => (
          <label
            key={f}
            style={{ display: "inline-flex", gap: 6, alignItems: "center" }}
          >
            <input
              type="checkbox"
              checked={flagValues[f]}
              onChange={(e) =>
                setFlagValues({ ...flagValues, [f]: e.target.checked })
              }
            />
            <span className="v1-mono">{f}</span>
          </label>
        ))}
      </div>
      <div className="v4-row" style={{ gap: 8 }}>
        <button
          type="button"
          className="button button-primary"
          data-testid="ps-save"
          disabled={busy || !formValid}
          onClick={() => void saveEntry()}
        >
          {busy ? "Working…" : "Save entry"}
        </button>
        <button
          type="button"
          className="button"
          data-testid="ps-apply"
          disabled={busy}
          onClick={() => void applyNow()}
        >
          Reconcile now
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        The journal is 0600 agent state. Apply drives the privileged bridge-port
        launcher, which refuses any port that is not currently a bridge member.
        A locked port without allow-entries passes no new MACs — pin the static
        FDB entries first.
      </p>
      <DhcpsnoopPanel client={client} />
    </PageFrame>
  );
}

type SnoopState = {
  desired?: {
    enabled?: boolean;
    bridge?: string;
    ports?: { name: string; trusted: boolean }[];
  };
  counters?: {
    enabled?: boolean;
    untrustedPorts?: string[];
    bindingCount?: number;
    drops?: Record<string, number>;
  };
};

/**
 * DhcpsnoopPanel renders the DHCP snooping / DAI enforcement state:
 * the atomic bridge-family nft batch applied through the scoped
 * launcher, the live binding count from the authoritative dnsmasq
 * lease file, and the per-port drop counters. The toggle posts the
 * durable desired state; apply runs the capability preflight first and
 * fails closed with the precise kernel error.
 */
export function DhcpsnoopPanel({ client }: { client: APIClient }) {
  const [state, setState] = useState<SnoopState | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  const load = (signal?: AbortSignal) => {
    client.fetchDhcpSnoop({ signal }).then((r) => {
      if (r.ok) setState(r.data as SnoopState);
    });
  };
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    return () => ctl.abort();
  }, [client]);
  if (!state) return null;
  const counters = state.counters || {};
  const desired = state.desired || {};
  const act = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true);
    setNote(null);
    try {
      await fn();
      setNote(done);
      load();
    } catch (err) {
      setNote(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };
  const toggle = () =>
    act(
      () =>
        client.putDhcpSnoop({
          schemaVersion: 1,
          enabled: !desired.enabled,
          bridge: desired.bridge,
          ports: desired.ports,
          leaseFile: undefined,
        }),
      desired.enabled ? "snooping disabled" : "snooping enabled",
    );
  return (
    <section className="v1-panel" data-testid="dhcpsnoop-panel">
      <h3 className="v1-h3">DHCP snooping / DAI</h3>
      <p className="v1-mute v1-fs-sm">
        {counters.enabled
          ? `enforced on bridge ${desired.bridge} · untrusted: ${
              (counters.untrustedPorts || []).join(", ") || "—"
            } · bindings: ${counters.bindingCount ?? 0}`
          : "not enforced; bindings refresh from the managed lease file"}
      </p>
      {counters.drops && Object.keys(counters.drops).length > 0 && (
        <p className="v1-mute v1-fs-xs">
          drop counters:{" "}
          {Object.entries(counters.drops)
            .map(([k, v]) => `${k}=${v}`)
            .join(", ")}
        </p>
      )}
      <div className="v1-row">
        <button
          type="button"
          className="v1-btn"
          data-testid="dhcpsnoop-toggle"
          disabled={busy}
          onClick={() => void toggle()}
        >
          {desired.enabled ? "Disable" : "Enable"}
        </button>
        <button
          type="button"
          className="v1-btn v1-btn-ghost"
          data-testid="dhcpsnoop-reapply"
          disabled={busy || !desired.enabled}
          onClick={() =>
            void act(() => client.applyDhcpSnoop(), "bindings re-synced")
          }
        >
          Re-sync bindings
        </button>
      </div>
      {note && <p className="v1-mute v1-fs-xs">{note}</p>}
    </section>
  );
}
