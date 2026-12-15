/**
 * DuckOS V1 — Telemetry / Integrations (P064) page.
 *
 * Renders the integration surfaces that actually exist: the signed
 * webhook registry (delivery honestly not implemented — see P080),
 * the diagnostics export surfaces that DO exist (Audit, Events,
 * Logs, backup archives), and the no-telemetry statement from P070.
 * External telemetry pipelines are not implemented in V1 — stated.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Webhook {
  id?: string;
  url?: string;
  events?: string[];
}

export function TelemetryPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [webhooks, setWebhooks] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchWebhooks({ signal: ctl.signal }).then(setWebhooks);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!webhooks)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!webhooks.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={webhooks.reason === "missing" ? "missing-contract" : "error"}
          body={webhooks.message}
        />
      </PageFrame>
    );

  const list = ((webhooks.data as { webhooks?: Webhook[] }).webhooks ??
    []) as Webhook[];

  return (
    <PageFrame page={page} bundle={bundle}>
      <div className="v1-banner" data-state="warn" role="alert">
        External telemetry pipelines are not implemented in V1: the router ships
        no telemetry collector and does not push metrics anywhere. The
        integration surfaces that DO exist are listed below.
      </div>
      <RuntimeEvidencePanel
        title="Integration surfaces"
        rows={[
          { key: "webhook endpoints", value: list.length },
          { key: "delivery", value: "not implemented (see Webhooks)" },
          { key: "export surfaces", value: "Audit, Events, Logs, Backup" },
        ]}
      />
      <div className="v1-card">
        <div className="card-head">
          <h3>Webhook endpoints (registry)</h3>
        </div>
        {list.length === 0 ? (
          <p className="v1-mute">
            No webhook endpoints registered (see Webhooks, P080).
          </p>
        ) : (
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>Id</th>
                  <th>URL</th>
                  <th>Events</th>
                </tr>
              </thead>
              <tbody>
                {list.map((w) => (
                  <tr key={w.id}>
                    <td className="v1-mono">{w.id}</td>
                    <td className="v1-mono v1-fs-xs">{w.url}</td>
                    <td>{(w.events ?? []).join(", ") || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
      <div className="v1-card">
        <div className="card-head">
          <h3>Operator-driven export surfaces</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            Audit (P085): config journal readback, downloadable per session
          </li>
          <li>Events (P084): the descending journal merge</li>
          <li>Logs (P083): bounded journal snapshots you capture</li>
          <li>Backup (P068): signed archives you export yourself</li>
        </ul>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Every export is operator-initiated and local. No background metric push
        exists in this build; a pipeline integration would land behind the
        webhook registry with its own honest delivery flag.
      </p>
    </PageFrame>
  );
}
