/**
 * DuckOS V1 — Retention / Storage Pressure (P092) page.
 *
 * Surfaces the bounded-retention facts the system actually has:
 * the config journal shape, the diagnostics job store, the metric
 * history ring, and the real storage numbers from the capabilities
 * report. Reads only — retention policy edits stay with the journal
 * owners (every store is already bounded by construction).
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface RetentionRow {
  store: string;
  bound: string;
  note: string;
}

export function RetentionPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [caps, setCaps] = useState<FetchResult<unknown> | null>(null);
  const [diag, setDiag] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchCapabilities({ signal: ctl.signal, fallbackToMissing: true })
      .then(setCaps);
    client.fetchDiagJobs({ signal: ctl.signal }).then(setDiag);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!caps || !diag)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!caps.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={caps.reason === "missing" ? "missing-contract" : "error"}
          body={caps.message}
        />
      </PageFrame>
    );

  const cap = (caps.data ?? {}) as {
    storage?: { freeBytes?: number; totalBytes?: number; path?: string };
  };
  const jobs =
    ((diag.ok ? diag.data : null) as { jobs?: unknown[] })?.jobs ?? [];
  const fmtGB = (n?: number) =>
    typeof n === "number"
      ? `${(n / (1024 * 1024 * 1024)).toFixed(1)} GiB`
      : "—";

  const rows: RetentionRow[] = [
    {
      store: "config journal (state.Store)",
      bound: "durable, revision-capped by the apply window",
      note: "every accepted apply appends; rollback restores the previous revision",
    },
    {
      store: "diagnostics jobs",
      bound: "bounded store (job count + byte caps)",
      note: `currently ${jobs.length} stored`,
    },
    {
      store: "metrics history ring",
      bound: "oldest-first bounded ring",
      note: "served by /agent/v1/history",
    },
    {
      store: "backup archives",
      bound: "on the backup root, operator-managed",
      note: "export/import via the backup surface",
    },
  ];

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Storage pressure"
        rows={[
          { key: "state path", value: cap.storage?.path ?? "—", mono: true },
          { key: "free", value: fmtGB(cap.storage?.freeBytes), mono: true },
          { key: "total", value: fmtGB(cap.storage?.totalBytes), mono: true },
        ]}
      />
      <div className="v1-tablewrap">
        <table className="v1-table">
          <thead>
            <tr>
              <th>Store</th>
              <th>Retention bound</th>
              <th>Note</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.store}>
                <td className="v1-mono">{r.store}</td>
                <td>{r.bound}</td>
                <td>{r.note}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Every durable store in DuckOS is bounded by construction — the retention
        policy IS the store's own bound, not a separate knob this page would
        invent. Free-space pressure is observable through the capabilities
        report and the doctor's disk checks.
      </p>
    </PageFrame>
  );
}
