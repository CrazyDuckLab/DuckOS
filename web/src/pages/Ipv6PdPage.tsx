// Ipv6PdPage: P026 — IPv6 Addressing / Prefix Delegation. Live read
// of the durable PD plan (durable 0600 journal, fed by the WAN DHCPv6
// client) with the honest phase model: delegated plans show the
// derived LAN /64s, the dnsmasq RA/DNS sections and the WAN service
// state; withdrawn/errored plans say exactly that — no fake
// "currently active delegated prefix" when only an IA_NA lease or a
// stale journal exists.
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { type PageMeta } from "../pages/registry";
import { type Messages } from "../i18n/messages";

type PdPlan = {
  schemaVersion?: number;
  phase?: "delegated" | "withdrawn" | "error";
  wanIface?: string;
  delegated?: string;
  lanLen?: number;
  lans?: { iface: string; prefix: string }[];
  dnsServers?: string[];
  updatedAt?: string;
  lastError?: string;
};

type PdEnvelope = {
  state?: PdPlan;
  service?: { iface?: string; running?: boolean; lastError?: string };
};

export function Ipv6PdPage({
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
  const [note, setNote] = useState<string | null>(null);

  const load = (signal?: AbortSignal) => {
    client.fetchIpv6pd({ signal, fallbackToMissing: true }).then(setResult);
  };
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    return () => ctl.abort();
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

  const env = (result.data || {}) as PdEnvelope;
  const plan = env.state || {};
  const service = env.service || {};

  const withdraw = async () => {
    setBusy(true);
    setNote(null);
    try {
      await client.ipv6pdWithdraw();
      setNote(
        "prefix plan withdrawn; the delegated prefixes are cleared from the render",
      );
    } catch (err) {
      setNote(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
      load();
    }
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      <section className="v1-panel" data-testid="ipv6pd-panel">
        <h3 className="v1-h3">Prefix Delegation (WAN DHCPv6)</h3>
        <p className="v1-mute v1-fs-sm">
          {service.running
            ? `WAN client running on ${service.iface || "wan"} (IA_PD requested); the lease journal is durable`
            : `WAN client not running${service.lastError ? `: ${service.lastError}` : ""}`}
        </p>
        {plan.phase === "delegated" ? (
          <div>
            <p className="v1-mute">
              delegated {plan.delegated} · LANs at /{plan.lanLen ?? 64} ·
              updated{" "}
              {plan.updatedAt ? new Date(plan.updatedAt).toLocaleString() : "—"}
            </p>
            <table className="v1-table">
              <thead>
                <tr>
                  <th>LAN</th>
                  <th>Derived prefix</th>
                </tr>
              </thead>
              <tbody>
                {(plan.lans || []).map((l) => (
                  <tr key={l.iface}>
                    <td>{l.iface}</td>
                    <td className="v1-mono">{l.prefix}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {(plan.dnsServers || []).length > 0 && (
              <p className="v1-mute v1-fs-sm">
                RDNSS advertised: {(plan.dnsServers || []).join(", ")}
              </p>
            )}
          </div>
        ) : plan.phase === "error" ? (
          <p className="v1-mute">
            allocation refused: {plan.lastError || "unknown error"}
          </p>
        ) : (
          <p className="v1-mute">
            no active delegation — no prefix is advertised as delegated
          </p>
        )}
        {plan.phase === "delegated" && (
          <div className="v1-row">
            <button
              type="button"
              className="v1-btn v1-btn-ghost"
              data-testid="ipv6pd-withdraw"
              disabled={busy}
              onClick={() => void withdraw()}
            >
              Withdraw plan
            </button>
          </div>
        )}
        {note && <p className="v1-mute v1-fs-xs">{note}</p>}
      </section>
    </PageFrame>
  );
}
