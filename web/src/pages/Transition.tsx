/**
 * DuckOS V1 — IPv6 Transition / CGNAT (P039) page.
 *
 * Live kernel observation: IPv6 NAT statements in the running
 * ruleset (NAT66 evidence), CGNAT-range evaluation of the actual
 * interface addresses (RFC 6598), and the transition readyness
 * verdict. Read-only; configuration flows through the canonical
 * firewall objects (family-aware — IPv6 snat/dnat are already
 * modelable there).
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Statement {
  chain: string;
  kind: string;
  detail?: string;
}
interface Snapshot {
  supported?: boolean;
  reason?: string;
  statements?: Statement[];
  cgnatAddresses?: string[];
  kernelNat66?: boolean;
}

export function TransitionPage({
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
    client.fetchNat66({ signal: ctl.signal }).then(setResult);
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

  const snap = (result.data ?? {}) as Snapshot;
  const statements = snap.statements ?? [];
  const cgnat = snap.cgnatAddresses ?? [];

  return (
    <PageFrame page={page} bundle={bundle}>
      {!snap.supported && (
        <div className="v1-banner" data-state="warn" role="status">
          {snap.reason || "The transition snapshot is unavailable."}
        </div>
      )}
      <RuntimeEvidencePanel
        title="IPv6 transition readback"
        rows={[
          { key: "IPv6 NAT statements", value: statements.length },
          {
            key: "kernel NAT66 active",
            value: snap.kernelNat66 ? "yes" : "no",
          },
          { key: "CGNAT addresses", value: cgnat.length },
        ]}
      />

      {cgnat.length > 0 && (
        <div className="v1-banner" data-state="warn" role="alert">
          CGNAT detected on: {cgnat.join(", ")} — the uplink is behind
          carrier-grade NAT; native inbound IPv6 is not available on this path.
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Observed IPv6 NAT statements</h3>
      {statements.length === 0 ? (
        <p className="v1-mute" data-testid="nat66-empty">
          No IPv6 NAT statements in the live ruleset — the ruleset does not
          perform NAT66/CGNAT translation.
        </p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Chain</th>
                <th>Kind</th>
                <th>Detail</th>
              </tr>
            </thead>
            <tbody>
              {statements.map((s, i) => (
                <tr key={`${s.chain}-${i}`} data-testid={`nat66-${i}`}>
                  <td className="v1-mono">{s.chain}</td>
                  <td>
                    <span className="v1-pill" data-state="good">
                      {s.kind}
                    </span>
                  </td>
                  <td className="v1-mono v1-fs-xs">{s.detail ?? "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Live ruleset readback through the privileged nft launcher; CGNAT
        evaluation applies RFC 6598 range checks to the kernel&apos;s actual
        interface addresses. Configuration flows through the canonical firewall
        objects — the renderer is family-aware, so IPv6 snat/dnat are modelable
        there.
      </p>
    </PageFrame>
  );
}
