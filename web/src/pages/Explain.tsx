/**
 * DuckOS V1 — Explain Why / What-if (P086) page.
 *
 * Asks the privileged agent to explain the path between two
 * endpoints and renders the honest hop chain: each hop carries its
 * evidence (observed vs configured), decision and the stop reason on
 * refusals. Nothing is invented — the chain is the agent's verdict.
 */
import { useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Hop {
  kind?: string;
  label?: string;
  evidence?: string;
  decision?: string;
  reason?: string;
  detail?: Record<string, string>;
}
interface Chain {
  schemaVersion?: string;
  at?: string;
  source?: { address?: string };
  destination?: { address?: string };
  hops?: Hop[];
  verdict?: string;
  summary?: string;
}

export function ExplainPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [src, setSrc] = useState("");
  const [dst, setDst] = useState("");
  const [busy, setBusy] = useState(false);
  const [chain, setChain] = useState<Chain | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [raw, setRaw] = useState<FetchResult<unknown> | null>(null);

  const srcValid = /^(\d{1,3}(?:\.\d{1,3}){3})$/.test(src.trim());
  const dstValid = dst.trim().length >= 3;

  const ask = async () => {
    setBusy(true);
    setError(null);
    setChain(null);
    const res = await client.explainPath(src.trim(), dst.trim());
    setRaw(res);
    setBusy(false);
    if (res.ok) {
      setChain((res.data ?? {}) as Chain);
    } else {
      setError(res.message);
    }
  };

  const verdictTone = (v?: string) =>
    v === "allow" ? "good" : v === "deny" ? "bad" : "warn";

  return (
    <PageFrame page={page} bundle={bundle}>
      <h3 style={{ margin: "0 0 8px" }}>Explain a path</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 220 }}
          placeholder="Source IPv4 (e.g. 10.0.0.50)"
          aria-label="Source address"
          value={src}
          onChange={(e) => setSrc(e.target.value)}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 260 }}
          placeholder="Destination (address or name)"
          aria-label="Destination"
          value={dst}
          onChange={(e) => setDst(e.target.value)}
        />
        <button
          type="button"
          className="button button-primary"
          data-testid="explain-ask"
          disabled={busy || !srcValid || !dstValid}
          onClick={() => void ask()}
        >
          {busy ? "Explaining…" : "Explain path"}
        </button>
      </div>

      {error && (
        <div
          className="v1-banner"
          data-state="bad"
          role="alert"
          data-testid="explain-error"
        >
          {error}
        </div>
      )}

      {chain && (
        <>
          <RuntimeEvidencePanel
            title={`Verdict: ${chain.verdict ?? "unknown"}`}
            rows={[
              { key: "summary", value: chain.summary ?? "—" },
              { key: "hops", value: (chain.hops ?? []).length },
              { key: "evaluated at", value: chain.at ?? "—" },
            ]}
          />
          <div
            className="v1-banner"
            data-state={verdictTone(chain.verdict)}
            role="status"
            data-testid="explain-verdict"
          >
            <strong>{chain.verdict ?? "unknown"}</strong> {chain.summary}
          </div>
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>Stage</th>
                  <th>Detail</th>
                  <th>Evidence</th>
                  <th>Decision</th>
                  <th>Reason</th>
                </tr>
              </thead>
              <tbody>
                {(chain.hops ?? []).map((h, i) => (
                  <tr key={i} data-testid={`explain-hop-${i}`}>
                    <td className="v1-mono">{h.label ?? h.kind}</td>
                    <td className="v1-mono v1-fs-xs">
                      {Object.entries(h.detail ?? {})
                        .map(([k, v]) => `${k}=${v}`)
                        .join(" · ") || "—"}
                    </td>
                    <td>{h.evidence ?? "—"}</td>
                    <td>
                      <span
                        className="v1-pill"
                        data-state={verdictTone(h.decision)}
                      >
                        {h.decision ?? "—"}
                      </span>
                    </td>
                    <td>{h.reason ?? "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      <p className="v1-subtle v1-fs-xs">
        The chain is computed by the privileged agent from real runtime sources:
        kernel link facts, the nftables ruleset through the privileged launcher,
        the main routing table, dnsmasq records and multiwan health. Every hop
        is labeled observed or configured; the agent never fabricates evidence.
        {raw && !raw.ok ? "" : ""}
      </p>
    </PageFrame>
  );
}
