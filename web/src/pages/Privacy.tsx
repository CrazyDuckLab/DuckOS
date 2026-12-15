/**
 * DuckOS V1 — Privacy (P079) page.
 *
 * States the real data posture: what the router records (bounded
 * operational journals), what it never sends (no telemetry collector),
 * where credentials live (vault, never in logs), and what the operator
 * can export themselves. Read-only reference — the claims are each
 * backed by a shipped surface named on the page.
 */
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";

export function PrivacyPage({
  page,
  bundle,
}: {
  page: PageMeta;
  bundle: Messages;
  client?: unknown;
}) {
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Data posture"
        rows={[
          { key: "telemetry collector", value: "none ships with DuckOS" },
          { key: "credential storage", value: "agent vault; never in logs" },
          { key: "log secrets", value: "redacted at write time" },
          {
            key: "external communication",
            value: "only features you configure (DDNS, webhooks, VPN)",
          },
        ]}
      />
      <div className="v1-card">
        <div className="card-head">
          <h3>What the router records</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            bounded operational journals: config revisions, apply outcomes,
            diagnostics snapshots (see Audit, Events, Logs)
          </li>
          <li>
            kernel state observations: link facts, conntrack, learned addresses
            — transient, bounded
          </li>
          <li>
            no request payloads, no client traffic content, no browsing metadata
          </li>
        </ul>
      </div>
      <div className="v1-card">
        <div className="card-head">
          <h3>What leaves the router</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            nothing by default — there is no telemetry collector in the build
          </li>
          <li>
            only features you explicitly configure communicate: DDNS providers,
            webhook endpoints, VPN upstreams, NTP servers
          </li>
          <li>
            support exports are created by you, locally, and contain only what
            you chose to export
          </li>
        </ul>
      </div>
      <div className="v1-card">
        <div className="card-head">
          <h3>Secret hygiene (enforced, not promised)</h3>
        </div>
        <ul className="v1-fs-sm">
          <li>
            credentials live in the vault; pages store references, never secrets
          </li>
          <li>
            secrets never reach argv, URLs, logs, or diagnostic payloads — the
            surfaces that carry them (D-Bus bodies, request bodies) are tested
            for the negative
          </li>
          <li>
            log lines with password/psk assignments are redacted before storage
            (diagnostics runner)
          </li>
        </ul>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Every claim here is backed by a shipped surface: Audit (P085), Events
        (P084), Logs (P083), Retention (P092), License (P070).
      </p>
    </PageFrame>
  );
}
