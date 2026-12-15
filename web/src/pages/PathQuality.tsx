/**
 * DuckOS V1 — Path Quality / SD-WAN (P020) page.
 *
 * Read-only scoring view over the REAL recorded multiwan probes: per
 * policy, per path — latency, loss, brownout verdicts with reasons,
 * and the deterministic winner from the sdwan scorer. No synthetic
 * evidence: a WAN without recorded probes renders an honest
 * "no recorded probes" row, and a host without a probe source is
 * honestly unavailable.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type PageMeta } from "../pages/registry";
import { v4t } from "../i18n/v4-strings";
import { useLocale } from "../i18n/useLocale";
import { V4PageFrame } from "../components/PageFrame";

interface PathView {
  pathId: string;
  wan: string;
  latencyMs?: number;
  lossPct?: number;
  reachable: boolean;
  score?: number;
  brownout: boolean;
  reason?: string;
  selected: boolean;
  evidence?: string;
}
interface PolicyView {
  id: string;
  name: string;
  paths: PathView[];
  selected?: string;
  thresholds: { latencyMs: number; jitterMs: number; lossPct: number };
}
interface Snapshot {
  schemaVersion: number;
  observedAt?: string;
  supported: boolean;
  reason?: string;
  policies?: PolicyView[];
}

export function PathQualityPage({
  page,
  bundle: _bundle,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchSdwan({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!result) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>{v4t(locale, "sys.loading")}</h3>
        </div>
      </V4PageFrame>
    );
  }
  if (!result.ok) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>
            {result.reason === "missing"
              ? v4t(locale, "sys.contractMissing")
              : v4t(locale, "sys.error")}
          </h3>
          <p>{result.message}</p>
        </div>
      </V4PageFrame>
    );
  }
  const snap = (result.data ?? {}) as Snapshot;
  const policies = snap.policies ?? [];
  return (
    <V4PageFrame page={page} locale={locale}>
      {!snap.supported && (
        <div className="v4-banner" role="status" data-kind="warn">
          {snap.reason || "Path quality scoring is not available."}
        </div>
      )}
      {policies.length === 0 && snap.supported && (
        <p className="v4-mute">
          No SD-WAN policies are registered. Policies score the recorded
          multiwan probes; the authoritative selection stays in Multi-WAN.
        </p>
      )}
      {policies.map((p) => (
        <div key={p.id} className="v4-page-section">
          <div className="v4-card">
            <div className="v4-card-head">
              <h3>
                {p.name} <span className="v4-mono v4-fs-xs">({p.id})</span>
              </h3>
              <span className="v4-pill" data-kind="muted">
                selected: {p.selected || "—"}
              </span>
            </div>
            <div className="v4-table-wrap">
              <table className="v4-table">
                <thead>
                  <tr>
                    <th>Path</th>
                    <th>WAN</th>
                    <th>Latency</th>
                    <th>Loss</th>
                    <th>Brownout</th>
                    <th>Selected</th>
                  </tr>
                </thead>
                <tbody>
                  {p.paths.map((path) => (
                    <tr
                      key={path.pathId}
                      data-testid={`pq-path-${p.id}-${path.pathId}`}
                    >
                      <td className="v4-mono">{path.pathId}</td>
                      <td className="v4-mono">{path.wan}</td>
                      <td data-testid={`pq-lat-${p.id}-${path.pathId}`}>
                        {path.reachable && typeof path.latencyMs === "number"
                          ? `${path.latencyMs.toFixed(1)} ms`
                          : "—"}
                      </td>
                      <td data-testid={`pq-loss-${p.id}-${path.pathId}`}>
                        {path.reachable && typeof path.lossPct === "number"
                          ? `${path.lossPct}%`
                          : "—"}
                      </td>
                      <td>
                        {path.brownout ? (
                          <span
                            className="v4-status-pill"
                            data-tone="warn"
                            title={path.reason}
                          >
                            brownout{path.reason ? `: ${path.reason}` : ""}
                          </span>
                        ) : (
                          <span className="v4-status-pill" data-tone="ok">
                            healthy
                          </span>
                        )}
                      </td>
                      <td>
                        {path.selected ? (
                          <span className="v4-status-pill" data-tone="ok">
                            winner
                          </span>
                        ) : (
                          "—"
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="v4-mute v4-fs-xs">
              Brownout thresholds: latency &gt; {p.thresholds.latencyMs} ms,
              loss &gt; {p.thresholds.lossPct}%. Scores reflect the recorded
              probe ring; routing decisions remain in Multi-WAN.
            </p>
          </div>
        </div>
      ))}
    </V4PageFrame>
  );
}
