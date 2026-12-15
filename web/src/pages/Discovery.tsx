/**
 * DuckOS V1 — Discovery / LLDP (P011) and Port Security (P012)
 * observation page.
 *
 * The kernel-native discovery surface is the learned-address tables:
 * bridge FDB (MAC learning — what discovery actually observes on L2)
 * and the IP neighbor table. Port-security evidence is the MAC limit
 * per port derivable from the FDB. No LLDP daemon is shipped: this
 * page states that honestly and shows what the kernel observes
 * instead of inventing neighbor lists.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface FDBEntry {
  iface: string;
  mac: string;
  vlan?: string;
  offload?: boolean;
  external?: boolean;
}
interface NeighEntry {
  iface: string;
  ip: string;
  mac?: string;
  state?: string;
  router?: boolean;
}
interface LinkTools {
  fdb: FDBEntry[];
  neighbors: NeighEntry[];
  reason?: string;
}

export function DiscoveryPage({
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
    client.fetchLinkTools({ signal: ctl.signal }).then(setResult);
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

  const snap = (result.data ?? {}) as LinkTools;
  const fdb = snap.fdb ?? [];
  const neigh = (snap.neighbors ?? []).filter((n) => n.mac);
  const perIface = new Map<string, number>();
  for (const e of fdb) perIface.set(e.iface, (perIface.get(e.iface) ?? 0) + 1);

  return (
    <PageFrame page={page} bundle={bundle}>
      {snap.reason && (
        <div className="v1-banner" data-state="warn" role="status">
          {snap.reason}
        </div>
      )}
      <div className="v1-banner" data-state="warn" role="status">
        No LLDP daemon ships with this build: L2 discovery here is what the
        kernel actually learns — the bridge FDB and the IP neighbor table. An
        LLDP sender is a separate integration and is not claimed.
      </div>
      <RuntimeEvidencePanel
        rows={[
          { key: "fdb entries", value: fdb.length },
          { key: "neighbors", value: neigh.length },
          { key: "interfaces learning", value: perIface.size },
        ]}
      />

      <h3 style={{ margin: "18px 0 8px" }}>Learned MACs (bridge FDB)</h3>
      {fdb.length === 0 ? (
        <p className="v1-mute">No learned entries.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Interface</th>
                <th>MAC</th>
                <th>VLAN</th>
                <th>Flags</th>
              </tr>
            </thead>
            <tbody>
              {fdb.map((e, i) => (
                <tr key={`${e.iface}-${e.mac}-${i}`} data-testid={`fdb-${i}`}>
                  <td className="v1-mono">{e.iface}</td>
                  <td className="v1-mono">{e.mac}</td>
                  <td className="v1-mono">{e.vlan || "—"}</td>
                  <td>
                    {e.offload ? (
                      <span className="v1-pill" data-state="muted">
                        offloaded
                      </span>
                    ) : e.external ? (
                      <span className="v1-pill" data-state="muted">
                        extern
                      </span>
                    ) : (
                      <span className="v1-pill" data-state="good">
                        learned
                      </span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>IP neighbors</h3>
      {neigh.length === 0 ? (
        <p className="v1-mute">No resolved neighbors.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Interface</th>
                <th>IP</th>
                <th>MAC</th>
                <th>State</th>
                <th>Router</th>
              </tr>
            </thead>
            <tbody>
              {neigh.map((n, i) => (
                <tr key={`${n.iface}-${n.ip}-${i}`} data-testid={`neigh-${i}`}>
                  <td className="v1-mono">{n.iface}</td>
                  <td className="v1-mono">{n.ip}</td>
                  <td className="v1-mono">{n.mac}</td>
                  <td>{n.state ?? "—"}</td>
                  <td>{n.router ? "yes" : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Read-only kernel tables through the privileged agent. Port security
        (DHCP snooping, DAI) is not implemented by this kernel surface and is
        not claimed.
      </p>
    </PageFrame>
  );
}
