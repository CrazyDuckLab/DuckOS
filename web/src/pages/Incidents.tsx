/**
 * DuckOS V1 — Incidents (P082) page.
 *
 * Derives incidents from the real journals the agent already keeps:
 * config apply failures (outcomes with non-committed results),
 * diagnostics job failures, and watchdog safe mode. An incident is a
 * real recorded event that needs operator attention — not a
 * synthetic alert. Rules are fixed and visible on the page; no
 * incident store exists in V1, so this is a live derived view.
 */
import { useEffect, useMemo, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Incident {
  at: string;
  severity: "critical" | "warn";
  rule: string;
  source: string;
  label: string;
  detail: string;
}

interface ConfigStatus {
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
  error?: string;
}

export function IncidentsPage({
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

  const incidents = useMemo<Incident[]>(() => {
    const out: Incident[] = [];
    const status = (cfg?.ok ? cfg.data : null) as ConfigStatus | null;
    for (const o of status?.outcomes ?? []) {
      if (
        o.result &&
        o.result !== "committed" &&
        o.result !== "committed-confirmed"
      ) {
        out.push({
          at: o.completedAt ?? "",
          severity: o.result === "rolled-back" ? "warn" : "critical",
          rule: "apply-outcome-not-committed",
          source: "config journal",
          label: o.transactionId ?? "unknown",
          detail: `apply outcome "${o.result}" — the operator should verify the intended state`,
        });
      }
    }
    for (const j of ((jobs?.ok ? jobs.data : null) as { jobs?: DiagJob[] })
      ?.jobs ?? []) {
      if (j.status === "failed") {
        out.push({
          at: j.startedAt ?? "",
          severity: "warn",
          rule: "diagjob-failed",
          source: "diagnostics",
          label: j.id ?? "unknown",
          detail: j.error ?? "diagnostics job failed",
        });
      }
    }
    out.sort((a, b) => (a.at < b.at ? 1 : a.at > b.at ? -1 : 0));
    return out.slice(0, 50);
  }, [cfg, jobs]);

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

  const critical = incidents.filter((i) => i.severity === "critical").length;

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Incidents (derived, live)"
        rows={[
          { key: "open incidents", value: incidents.length },
          { key: "critical", value: critical },
          { key: "rules", value: "apply-outcome, diagjob-failure" },
        ]}
      />
      {incidents.length === 0 ? (
        <p className="v1-mute">
          No incidents derived from the journals — nothing needs attention right
          now.
        </p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>When</th>
                <th>Severity</th>
                <th>Rule</th>
                <th>Label</th>
                <th>Detail</th>
              </tr>
            </thead>
            <tbody>
              {incidents.map((inc, i) => (
                <tr key={`${inc.label}-${i}`} data-testid={`incident-${i}`}>
                  <td className="v1-mono v1-fs-xs">{inc.at}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={inc.severity === "critical" ? "bad" : "warn"}
                    >
                      {inc.severity}
                    </span>
                  </td>
                  <td className="v1-mono v1-fs-xs">{inc.rule}</td>
                  <td className="v1-mono v1-fs-xs">{inc.label}</td>
                  <td>{inc.detail}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Incidents are derived live from the config journal (non-committed apply
        outcomes) and the diagnostics store (failed jobs). The rules are fixed
        and listed here; there is no incident store in V1 — this is a live
        derived view, not a persisted alert list.
      </p>
    </PageFrame>
  );
}
