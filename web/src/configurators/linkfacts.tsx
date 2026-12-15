/**
 * DuckOS V1 — Interface subarea pages with real kernel readback.
 *
 * P008 Bridges and P009 Bonds render the actual kernel state from
 * /agent/v1/linkfacts (/sys/class/net): bridge member ports, VLAN
 * filtering and STP flags; bond mode, member slaves and the honest
 * LACP/oper-state aggregate. Editing flows through the canonical
 * Safe Apply objects — these pages are the observation plane.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface BridgeFact {
  name: string;
  members: string[];
  vlanFiltering: boolean;
  stp: boolean;
}
interface BondFact {
  name: string;
  mode: string;
  members: string[];
  lacpState: string;
}
interface LinkFacts {
  schemaVersion: number;
  sysClassNet: string;
  bridges: BridgeFact[];
  bonds: BondFact[];
}

function useLinkFacts(client: APIClient) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchLinkFacts({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);
  return result;
}

function factsFrame(
  page: PageMeta,
  bundle: Messages,
  result: FetchResult<unknown> | null,
  children: (f: LinkFacts) => React.ReactNode,
) {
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
  return (
    <PageFrame page={page} bundle={bundle}>
      {children((result.data ?? {}) as LinkFacts)}
    </PageFrame>
  );
}

export function BridgesPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const result = useLinkFacts(client);
  return factsFrame(page, bundle, result, (facts) => (
    <>
      <RuntimeEvidencePanel
        rows={[
          { key: "bridges", value: facts.bridges.length },
          {
            key: "vlan-filtered",
            value: facts.bridges.filter((b) => b.vlanFiltering).length,
          },
        ]}
      />
      {facts.bridges.length === 0 ? (
        <p className="v1-mute">No kernel bridges present.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Bridge</th>
                <th>Member ports</th>
                <th>VLAN filter</th>
                <th>STP</th>
              </tr>
            </thead>
            <tbody>
              {facts.bridges.map((b) => (
                <tr key={b.name} data-testid={`bridge-${b.name}`}>
                  <td className="v1-mono">{b.name}</td>
                  <td className="v1-mono">{b.members.join(", ") || "—"}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={b.vlanFiltering ? "good" : "muted"}
                    >
                      {b.vlanFiltering ? "on" : "off"}
                    </span>
                  </td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={b.stp ? "good" : "muted"}
                    >
                      {b.stp ? "on" : "off"}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Readback from the kernel bridge state; creation and edits run through
        Safe Apply network objects.
      </p>
    </>
  ));
}

export function BondsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const result = useLinkFacts(client);
  return factsFrame(page, bundle, result, (facts) => (
    <>
      <RuntimeEvidencePanel
        rows={[{ key: "bonds", value: facts.bonds.length }]}
      />
      {facts.bonds.length === 0 ? (
        <p className="v1-mute">No kernel bonds present.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Bond</th>
                <th>Mode</th>
                <th>Members</th>
                <th>State</th>
              </tr>
            </thead>
            <tbody>
              {facts.bonds.map((b) => (
                <tr key={b.name} data-testid={`bond-${b.name}`}>
                  <td className="v1-mono">{b.name}</td>
                  <td className="v1-mono">{b.mode}</td>
                  <td className="v1-mono">{b.members.join(", ") || "—"}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={
                        b.lacpState === "up"
                          ? "good"
                          : b.lacpState === "mixed"
                            ? "warn"
                            : "muted"
                      }
                    >
                      {b.lacpState}
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Readback from the kernel bonding state; LACP aggregates report the
        honest per-mode state (802.3ad ports, otherwise operstate).
      </p>
    </>
  ));
}
