/**
 * DuckOS V1 — License and Telemetry (P070) page.
 *
 * Renders the license facts the installation actually carries: the
 * build identity (version/commit from the build stamp served through
 * the api-surface schema header is not operator-visible, so this page
 * reads /api/v1/health + the ABOUT data already available), the
 * bundled license documents (LICENSE/COPYRIGHT ship in the artifacts
 * and in the repo), and a LOCAL telemetry preference toggle. The
 * toggle persists to localStorage only — DuckOS ships no telemetry
 * collector, and the page says so explicitly instead of implying an
 * external opt-out.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

const TELEMETRY_KEY = "duckos.telemetry.local-diagnostics";

export function LicensePage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [health, setHealth] = useState<FetchResult<unknown> | null>(null);
  const [telemetry, setTelemetry] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(TELEMETRY_KEY) === "1";
    } catch {
      return false;
    }
  });

  useEffect(() => {
    const ctl = new AbortController();
    client.fetchHealth({ signal: ctl.signal }).then(setHealth);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  const setTelemetryPref = (on: boolean) => {
    setTelemetry(on);
    try {
      window.localStorage.setItem(TELEMETRY_KEY, on ? "1" : "0");
    } catch {
      // storage disabled — the toggle stays session-scoped
    }
  };

  if (!health)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!health.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="error" body={health.message} />
      </PageFrame>
    );

  const doc = (health.data ?? {}) as {
    status?: string;
    schemaVersion?: string;
  };
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Build identity"
        rows={[
          { key: "status", value: doc.status ?? "—" },
          {
            key: "API schema version",
            value: doc.schemaVersion ?? "—",
            mono: true,
          },
        ]}
      />
      <div className="v1-card">
        <div className="card-head">
          <h3>License</h3>
        </div>
        <p className="v1-fs-sm">
          DuckOS is distributed under the terms shipped with the installation:{" "}
          <span className="v1-mono">LICENSE</span> and{" "}
          <span className="v1-mono">COPYRIGHT.md</span> in the artifact root and
          in the repository root. Bundled third-party software (Xray core)
          carries its own license document at{" "}
          <span className="v1-mono">xray-core/XRAY_CORE_LICENSE</span> in the
          artifact.
        </p>
      </div>
      <div className="v1-card">
        <div className="card-head">
          <h3>Telemetry</h3>
        </div>
        <p className="v1-fs-sm">
          DuckOS ships <strong>no telemetry collector</strong>: the router does
          not send usage data anywhere, and there is no external opt-out to
          manage. The toggle below is a{" "}
          <strong>local diagnostics preference</strong> stored in this browser
          only — it controls whether this browser includes extended diagnostics
          context in support exports you create yourself.
        </p>
        <label style={{ display: "inline-flex", gap: 8, alignItems: "center" }}>
          <input
            type="checkbox"
            checked={telemetry}
            data-testid="telemetry-toggle"
            onChange={(e) => setTelemetryPref(e.target.checked)}
          />
          include extended diagnostics in locally-created support exports
        </label>
      </div>
    </PageFrame>
  );
}
