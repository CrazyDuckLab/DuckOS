/**
 * DuckOS V1 — Events / Network Timeline (P084) page.
 *
 * Merges the real timestamped events the agent already records into
 * one descending timeline: configuration revisions and safe-apply
 * outcomes (config journal) plus diagnostics job runs. Every entry
 * carries its source; nothing is synthesized. Reads only — the
 * timeline is a projection of the authoritative journals.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface TimelineEvent {
  at: string;
  source: string;
  kind: string;
  label: string;
  state?: string;
}

interface ConfigStatus {
  current?: { id?: string; createdAt?: string };
  history?: Array<{ id?: string; createdAt?: string }>;
  outcomes?: Array<{
    transactionId?: string;
    result?: string;
    completedAt?: string;
  }>;
}

interface DiagJob {
  id?: string;
  kind?: string;
  status?: string;
  startedAt?: string;
}

function buildTimeline(
  cfg: ConfigStatus | null,
  jobs: DiagJob[],
): TimelineEvent[] {
  const events: TimelineEvent[] = [];
  for (const r of cfg?.history ?? []) {
    if (!r.createdAt) continue;
    events.push({
      at: r.createdAt,
      source: "config",
      kind: "revision",
      label: r.id ?? "unknown",
      state: r.id === cfg?.current?.id ? "current" : undefined,
    });
  }
  for (const o of cfg?.outcomes ?? []) {
    if (!o.completedAt) continue;
    events.push({
      at: o.completedAt,
      source: "config",
      kind: "apply",
      label: o.transactionId ?? "unknown",
      state: o.result,
    });
  }
  for (const j of jobs) {
    if (!j.startedAt) continue;
    events.push({
      at: j.startedAt,
      source: "diagjobs",
      kind: j.kind ?? "job",
      label: j.id ?? "unknown",
      state: j.status,
    });
  }
  events.sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : 0));
  return events.slice(0, 100);
}

export function EventsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [cfg, setCfg] = useState<FetchResult<unknown> | null>(null);
  const [jobs, setJobs] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchConfigStatus({ signal: ctl.signal, fallbackToMissing: true })
      .then(setCfg);
    client.fetchDiagJobs({ signal: ctl.signal }).then(setJobs);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!cfg || !jobs)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!cfg.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={cfg.reason === "missing" ? "missing-contract" : "error"}
          body={cfg.message}
        />
      </PageFrame>
    );

  const status = (cfg.data ?? {}) as ConfigStatus;
  const jobList =
    ((jobs.ok ? jobs.data : null) as { jobs?: DiagJob[] })?.jobs ?? [];
  const events = buildTimeline(status, jobList);

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "events (bounded)", value: events.length },
          { key: "config revisions", value: (status.history ?? []).length },
          { key: "diag jobs", value: jobList.length },
        ]}
      />
      {events.length === 0 ? (
        <p className="v1-mute">No timestamped events in the journals yet.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>When</th>
                <th>Source</th>
                <th>Kind</th>
                <th>Label</th>
                <th>State</th>
              </tr>
            </thead>
            <tbody>
              {events.map((e, i) => (
                <tr
                  key={`${e.source}-${e.label}-${i}`}
                  data-testid={`event-${i}`}
                >
                  <td className="v1-mono v1-fs-xs">{e.at}</td>
                  <td>{e.source}</td>
                  <td className="v1-mono">{e.kind}</td>
                  <td className="v1-mono v1-fs-xs">{e.label}</td>
                  <td>
                    {e.state ? (
                      <span
                        className="v1-pill"
                        data-state={
                          ["current", "succeeded", "committed"].includes(
                            e.state,
                          )
                            ? "good"
                            : ["failed", "rolled-back"].includes(e.state)
                              ? "bad"
                              : "muted"
                        }
                      >
                        {e.state}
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
      )}
      <p className="v1-subtle v1-fs-xs">
        Descending merge of the timestamped journals: the configuration history
        with apply outcomes, and the diagnostics job runs. Bounded at the latest
        100 events; this projection never invents entries.
      </p>
    </PageFrame>
  );
}
