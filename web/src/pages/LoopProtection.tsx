/**
 * DuckOS V1 — Loop and Storm Protection (P010) page.
 *
 * Renders per-bridge-port protection evidence from the kernel:
 * STP state per port, unicast/multicast flood flags (the kernel's
 * native storm-control surface), and the member's operational state.
 * Observation plane — configuration flows through Safe Apply.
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
  stpState?: string;
  unicastFlood?: string;
  multicastFlood?: string;
  operState?: string;
}
interface BridgeFact {
  name: string;
  members: string[];
  vlanFiltering: boolean;
  stp: boolean;
  ports?: PortFact[];
}
interface LinkFacts {
  bridges: BridgeFact[];
}

export function LoopProtectionPage({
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
    client.fetchLinkFacts({ signal: ctl.signal }).then(setResult);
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

  const facts = (result.data ?? {}) as LinkFacts;
  const bridges = facts.bridges ?? [];
  const floodOn = bridges
    .flatMap((b) => b.ports ?? [])
    .filter((p) => p.unicastFlood === "1").length;

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "bridges", value: bridges.length },
          {
            key: "bridges with STP",
            value: bridges.filter((b) => b.stp).length,
          },
          { key: "ports with unicast flood ON", value: floodOn },
        ]}
      />
      {bridges.length === 0 ? (
        <p className="v1-mute">
          No kernel bridges — no port protection surface.
        </p>
      ) : (
        bridges.map((b) => (
          <div key={b.name} className="v1-card" style={{ marginBottom: 12 }}>
            <div className="card-head">
              <h3>
                {b.name}{" "}
                <span className="v1-pill" data-state={b.stp ? "good" : "warn"}>
                  STP {b.stp ? "on" : "off"}
                </span>
              </h3>
            </div>
            <div className="v1-tablewrap">
              <table className="v1-table">
                <thead>
                  <tr>
                    <th>Port</th>
                    <th>STP state</th>
                    <th>Unicast flood</th>
                    <th>Multicast flood</th>
                    <th>Oper state</th>
                  </tr>
                </thead>
                <tbody>
                  {(b.ports ?? []).map((p) => (
                    <tr key={p.name} data-testid={`lp-${b.name}-${p.name}`}>
                      <td className="v1-mono">{p.name}</td>
                      <td className="v1-mono">{p.stpState ?? "—"}</td>
                      <td>
                        <span
                          className="v1-pill"
                          data-state={p.unicastFlood === "0" ? "good" : "warn"}
                        >
                          {p.unicastFlood === "1"
                            ? "on (flood)"
                            : p.unicastFlood === "0"
                              ? "off"
                              : "—"}
                        </span>
                      </td>
                      <td className="v1-mono">{p.multicastFlood ?? "—"}</td>
                      <td>{p.operState ?? "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ))
      )}
      <p className="v1-subtle v1-fs-xs">
        Kernel-native evidence: STP states and flood flags are the bridge&apos;s
        own loop/storm mitigation surface. BPDU-guard and rate-based storm
        control are not exposed by this kernel surface and are not claimed.
        Configuration runs through Safe Apply objects.
      </p>
    </PageFrame>
  );
}
