/**
 * DuckOS V1 — Logs / Live Tail (P083) page.
 *
 * Runs bounded journal snapshots through the agent's diagnostics
 * engine (system log, kernel/firewall log, dnsmasq trace) and
 * renders the stored job outputs. The runner sanitizes secret
 * assignments and caps output; unwired job kinds refuse honestly.
 * This is a bounded snapshot view, not an unbounded live tail.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Job {
  id?: string;
  kind?: string;
  status?: string;
  requestedBy?: string;
  startedAt?: string;
  outputLines?: string[];
  truncated?: boolean;
  error?: string;
}

const KINDS: Array<{ kind: string; label: string }> = [
  { kind: "log-snapshot", label: "System log" },
  { kind: "firewall-log", label: "Kernel / firewall log" },
  { kind: "dns-trace", label: "dnsmasq trace" },
];

export function LogsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const [selected, setSelected] = useState<string | null>(null);

  const load = (signal?: AbortSignal) =>
    client.fetchDiagJobs({ signal }).then(setResult);
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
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

  const jobs = ((result.data as { jobs?: Job[] }).jobs ?? []).slice(0, 20);
  const selectedJob = jobs.find((j) => j.id === selected) ?? null;

  const run = async (kind: string) => {
    setBusy(kind);
    setNote(null);
    const res = await client.runDiagJob(kind);
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
    };
    if (res.ok) {
      setNote({ tone: "ok", text: `Snapshot ${kind} captured.` });
    } else {
      setNote({
        tone: "bad",
        text: `Run refused: ${body.reason ?? res.message}`,
      });
    }
    await load();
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
      <RuntimeEvidencePanel
        rows={[{ key: "stored jobs", value: jobs.length }]}
      />

      <div className="v4-row" style={{ marginBottom: 12 }}>
        {KINDS.map((k) => (
          <button
            key={k.kind}
            type="button"
            className="button"
            data-testid={`logs-run-${k.kind}`}
            disabled={busy !== ""}
            onClick={() => void run(k.kind)}
          >
            {busy === k.kind ? "Capturing…" : `Capture ${k.label}`}
          </button>
        ))}
      </div>

      {jobs.length === 0 ? (
        <p className="v1-mute">No diagnostics jobs stored yet.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Job</th>
                <th>Kind</th>
                <th>Status</th>
                <th>Started</th>
                <th>Lines</th>
                <th>View</th>
              </tr>
            </thead>
            <tbody>
              {jobs.map((j) => (
                <tr key={j.id}>
                  <td className="v1-mono v1-fs-xs">{j.id}</td>
                  <td className="v1-mono">{j.kind}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={j.status === "succeeded" ? "good" : "bad"}
                    >
                      {j.status ?? "—"}
                      {j.truncated ? " (truncated)" : ""}
                    </span>
                  </td>
                  <td>{j.startedAt ?? "—"}</td>
                  <td>{(j.outputLines ?? []).length}</td>
                  <td>
                    <button
                      type="button"
                      className="button"
                      data-testid={`logs-view-${j.id}`}
                      onClick={() => setSelected(j.id ?? null)}
                    >
                      View
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {selectedJob && (
        <div className="v1-card" style={{ marginTop: 12 }}>
          <div className="card-head">
            <h3>Output — {selectedJob.id}</h3>
            <button
              type="button"
              className="button"
              onClick={() => setSelected(null)}
            >
              Close
            </button>
          </div>
          <pre
            className="v1-mono v1-fs-xs"
            data-testid="logs-output"
            style={{
              maxHeight: 420,
              overflow: "auto",
              whiteSpace: "pre-wrap",
              wordBreak: "break-all",
            }}
          >
            {(selectedJob.outputLines ?? []).join("\n") ||
              selectedJob.error ||
              "(empty)"}
          </pre>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Bounded snapshots (200 lines) read from the real systemd journal through
        the privileged agent; secret assignments are redacted before storage.
        Unwired diagnostics kinds refuse honestly. This is a snapshot view — an
        unbounded live tail is not exposed.
      </p>
    </PageFrame>
  );
}
