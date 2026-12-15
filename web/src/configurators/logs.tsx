/**
 * DuckOS V1 — Logs / Diagnostics area configurators (P082–P092).
 *
 * Live:
 *  - P087 Topology (existing Topology.tsx)
 *  - P089 Monitoring / History (via /overview)
 *  - P091 Doctor / Support (via /doctor)
 *
 * Stubs: incidents, logs, events, audit, explain, tools, speedlab, retention
 */
import { useEffect, useState } from "react";
import { LineChart, type ChartPoint } from "../components/charts/LineChart";
import { v4t } from "../i18n/v4-strings";
import { useLocale } from "../i18n/useLocale";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable, FilterBar } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { UnsupportedFeature } from "../components/UnsupportedFeature";

export function MonitoringPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const locale = useLocale();
  const [history, setHistory] = useState<FetchResult<unknown> | null>(null);
  const [watchdog, setWatchdog] = useState<FetchResult<unknown> | null>(null);

  const load = (signal?: AbortSignal) => {
    client.fetchHistory({ signal }).then(setHistory);
    client.fetchWatchdog({ signal }).then(setWatchdog);
  };
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    const timer = window.setInterval(() => load(), 30000);
    return () => {
      ctl.abort();
      window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!history)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!history.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={history.reason === "missing" ? "missing-contract" : "error"}
          body={history.message}
        />
      </PageFrame>
    );

  type Sample = {
    at: number;
    cpuPercent?: number | null;
    memUsedBytes?: number;
    uptimeSeconds?: number;
    ifaces?: Record<string, { rxBytes: number; txBytes: number }>;
    wanRttUs?: Record<string, number>;
  };
  const doc = history.data as { samples?: Sample[]; dropped?: number };
  const samples = doc.samples ?? [];
  const cpuSeries: ChartPoint[] = [];
  const memSeries: ChartPoint[] = [];
  const rxBps: ChartPoint[] = [];
  const txBps: ChartPoint[] = [];
  for (let i = 1; i < samples.length; i++) {
    const prev = samples[i - 1];
    const cur = samples[i];
    const dt = cur.at - prev.at;
    if (typeof cur.cpuPercent === "number")
      cpuSeries.push({ t: cur.at, v: cur.cpuPercent });
    memSeries.push({ t: cur.at, v: (cur.memUsedBytes ?? 0) / 1e6 });
    if (dt > 0 && cur.ifaces && prev.ifaces) {
      let rx = 0;
      let tx = 0;
      for (const [name, c] of Object.entries(cur.ifaces)) {
        const pr = prev.ifaces[name];
        if (!pr) continue;
        rx += Math.max(0, c.rxBytes - pr.rxBytes);
        tx += Math.max(0, c.txBytes - pr.txBytes);
      }
      rxBps.push({ t: cur.at, v: (rx * 8) / dt });
      txBps.push({ t: cur.at, v: (tx * 8) / dt });
    }
  }
  const fmtBps = (v: number) =>
    v >= 1e6
      ? `${(v / 1e6).toFixed(1)} Mb/s`
      : v >= 1e3
        ? `${(v / 1e3).toFixed(1)} kb/s`
        : `${Math.round(v)} b/s`;
  const wd = watchdog?.ok
    ? (watchdog.data as {
        safeMode: boolean;
        safeModeReason?: string;
        durableStatePath?: string;
        persistError?: string;
        targets?: Array<{
          name: string;
          healthy: boolean;
          lastError?: string;
          restarts: number;
        }>;
      })
    : null;

  return (
    <PageFrame page={page} bundle={bundle}>
      <p className="v4-mute">
        {samples.length > 0
          ? v4t(locale, "mon.samplesFormat", samples.length)
          : v4t(locale, "dash.historyEmpty")}
        {typeof doc.dropped === "number" && doc.dropped > 0
          ? ` · ${v4t(locale, "mon.droppedFormat", doc.dropped)}`
          : ""}
      </p>
      <div className="v4-grid-2">
        <article className="v4-stat" data-featured="true">
          <div className="v4-stat-label">{v4t(locale, "dash.cpu")}</div>
          <LineChart
            points={cpuSeries}
            unit="%"
            ariaLabel={v4t(locale, "dash.cpu")}
            color="var(--accent)"
            formatValue={(v) => `${v.toFixed(1)}%`}
          />
        </article>
        <article className="v4-stat" data-featured="true">
          <div className="v4-stat-label">{v4t(locale, "dash.memory")}</div>
          <LineChart
            points={memSeries}
            ariaLabel={v4t(locale, "dash.memory")}
            color="var(--violet)"
            formatValue={(v) => `${v.toFixed(0)} MB`}
          />
        </article>
        <article className="v4-stat" data-featured="true">
          <div className="v4-stat-label">{v4t(locale, "dash.download")}</div>
          <LineChart
            points={rxBps}
            ariaLabel={v4t(locale, "dash.download")}
            color="var(--info)"
            formatValue={fmtBps}
          />
        </article>
        <article className="v4-stat" data-featured="true">
          <div className="v4-stat-label">{v4t(locale, "dash.upload")}</div>
          <LineChart
            points={txBps}
            ariaLabel={v4t(locale, "dash.upload")}
            color="var(--warn)"
            formatValue={fmtBps}
          />
        </article>
      </div>

      {wd && (
        <div className="v4-card">
          <div className="v4-card-head">
            <h3>{v4t(locale, "mon.reliability")}</h3>
            <span
              className="v4-status-pill"
              data-tone={wd.safeMode ? "warn" : "ok"}
            >
              {wd.safeMode
                ? v4t(locale, "nav.safemode")
                : v4t(locale, "mon.watchdogOk")}
            </span>
            {wd.safeMode && wd.safeModeReason ? (
              <div className="v4-banner" data-kind="bad" role="alert">
                <strong>{v4t(locale, "mon.watchdogSafe")}</strong>{" "}
                {wd.safeModeReason}
              </div>
            ) : null}
            {wd.persistError ? (
              <div className="v4-banner" data-kind="warn" role="status">
                <strong>{v4t(locale, "mon.watchdogPersist")}</strong>{" "}
                {wd.persistError}
                {wd.durableStatePath ? (
                  <span className="v4-mono"> · {wd.durableStatePath}</span>
                ) : null}
              </div>
            ) : null}
          </div>
          <div className="v4-table-wrap">
            <table className="v4-table">
              <thead>
                <tr>
                  <th>{v4t(locale, "mon.colTarget")}</th>
                  <th>{v4t(locale, "mon.colHealth")}</th>
                  <th>{v4t(locale, "mon.colRestarts")}</th>
                  <th>{v4t(locale, "portal.lastError")}</th>
                </tr>
              </thead>
              <tbody>
                {(wd.targets ?? []).map((t) => (
                  <tr key={t.name}>
                    <td className="v4-mono">{t.name}</td>
                    <td>
                      <span
                        className="v4-status-pill"
                        data-tone={t.healthy ? "ok" : "warn"}
                      >
                        {t.healthy
                          ? v4t(locale, "mon.healthy")
                          : v4t(locale, "mon.unhealthy")}
                      </span>
                    </td>
                    <td>{t.restarts}</td>
                    <td className="v4-mono">{t.lastError || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </PageFrame>
  );
}

export function DoctorPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [severity, setSeverity] = useState<
    "all" | "warn" | "critical" | "info"
  >("all");
  const [query, setQuery] = useState("");
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchDoctor({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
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

  const findings = (
    Array.isArray(result.data)
      ? result.data
      : ((result.data as { findings?: Array<Record<string, unknown>> })
          .findings ?? [])
  ) as Array<Record<string, unknown>>;
  const filtered = findings.filter((f) => {
    const sv = String(f.severity ?? "").toLowerCase();
    if (severity === "warn" && !(sv === "warn" || sv === "warning"))
      return false;
    if (
      severity === "critical" &&
      !(sv === "critical" || sv === "error" || sv === "fatal")
    )
      return false;
    if (severity === "info" && !(sv === "info" || sv === "ok" || sv === "good"))
      return false;
    if (!query) return true;
    return `${f.component ?? ""} ${f.code ?? ""} ${f.message ?? ""}`
      .toLowerCase()
      .includes(query.toLowerCase());
  });

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "findings", value: findings.length },
          {
            key: "warnings",
            value: findings.filter((f) =>
              ["warn", "warning"].includes(
                String(f.severity ?? "").toLowerCase(),
              ),
            ).length,
          },
          {
            key: "critical",
            value: findings.filter((f) =>
              ["critical", "error", "fatal"].includes(
                String(f.severity ?? "").toLowerCase(),
              ),
            ).length,
          },
        ]}
      />
      <FilterBar
        value={query}
        onChange={setQuery}
        placeholder="Filter findings"
        right={
          <select
            className="v1-select"
            value={severity}
            onChange={(e) => setSeverity(e.target.value as typeof severity)}
            aria-label="Severity"
          >
            <option value="all">All severities</option>
            <option value="critical">Critical</option>
            <option value="warn">Warning</option>
            <option value="info">Info</option>
          </select>
        }
      />
      <DataTable
        rows={filtered}
        rowKey={(f, i) => String(f.code ?? f.component ?? i)}
        pageSize={20}
        emptyState="No findings."
        columns={[
          {
            key: "severity",
            label: "Severity",
            render: (f) => {
              const sv = String(f.severity ?? "info").toLowerCase();
              const tone = ["critical", "error", "fatal"].includes(sv)
                ? "bad"
                : ["warn", "warning"].includes(sv)
                  ? "warn"
                  : "good";
              return (
                <span className="v1-pill" data-state={tone}>
                  {String(f.severity ?? "info")}
                </span>
              );
            },
          },
          {
            key: "component",
            label: "Component",
            render: (f) => <strong>{String(f.component ?? "—")}</strong>,
          },
          {
            key: "code",
            label: "Code",
            mono: true,
            render: (f) => String(f.code ?? "—"),
          },
          { key: "message", label: "Message" },
        ]}
      />
    </PageFrame>
  );
}

export const LogsSubareaSpecs: Record<
  string,
  {
    columns: ReadonlyArray<{
      key: string;
      label: string;
      description?: string;
    }>;
    endpoint: string;
  }
> = {
  P082: {
    endpoint: "/api/v1/incidents",
    columns: [
      { key: "component", label: "Component" },
      { key: "severity", label: "Severity" },
      { key: "age", label: "Age" },
      { key: "evidence", label: "Evidence" },
    ],
  },
  P083: {
    endpoint: "/api/v1/logs",
    columns: [
      { key: "source", label: "Source" },
      { key: "severity", label: "Severity" },
      { key: "last_line", label: "Last line" },
    ],
  },
  P084: {
    endpoint: "/api/v1/events",
    columns: [
      { key: "time", label: "Time" },
      { key: "component", label: "Component" },
      { key: "severity", label: "Severity" },
      { key: "message", label: "Message" },
    ],
  },
  P085: {
    endpoint: "/api/v1/auth/audit",
    columns: [
      { key: "time", label: "Time" },
      { key: "actor", label: "Actor" },
      { key: "action", label: "Action" },
      { key: "result", label: "Result" },
    ],
  },
  P086: {
    endpoint: "/api/v1/engine/explain",
    columns: [
      { key: "question", label: "Question" },
      { key: "result", label: "Result" },
    ],
  },
  P088: {
    endpoint: "/api/v1/tools",
    columns: [
      { key: "tool", label: "Tool" },
      { key: "status", label: "Status" },
    ],
  },
  P090: {
    endpoint: "/api/v1/speedlab",
    columns: [
      { key: "direction", label: "Direction" },
      { key: "speed", label: "Speed" },
      { key: "latency", label: "Latency" },
    ],
  },
  P092: {
    endpoint: "/api/v1/retention",
    columns: [
      { key: "source", label: "Source" },
      { key: "retention", label: "Retention" },
      { key: "used", label: "Used" },
    ],
  },
};

export function LogsSubareaStub({
  page,
  bundle,
  spec,
}: {
  page: PageMeta;
  bundle: Messages;
  spec: {
    columns: ReadonlyArray<{
      key: string;
      label: string;
      description?: string;
    }>;
    endpoint: string;
  };
}) {
  return (
    <UnsupportedFeature
      page={page}
      bundle={bundle}
      contract={spec.endpoint}
      blocker="This diagnostics area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}
