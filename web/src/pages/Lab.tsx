/**
 * DuckOS V1 — Lab / Acceptance / Fault Evidence (P093) page.
 *
 * Renders the canonical acceptance scenario catalog from the agent
 * (R11 A..R + R12 1..65) with the in-process runner: locally
 * runnable scenarios (model validation, certificate parsing, schema
 * refusal, xray matrix) execute against production packages inside
 * the agent; OS/hardware-level scenarios report skip until an
 * isolated target (a registered test VM) exists.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Scenario {
  id: string;
  description: string;
}
interface Scenario {
  id: string;
  description: string;
}
interface ScenarioResult {
  id: string;
  outcome: "pass" | "fail" | "skip" | "pending";
  reason?: string;
  notes?: string;
}
interface Catalog {
  scenarios?: Scenario[];
  runnerImplemented?: boolean;
  reason?: string;
  lastRun?: ScenarioResult[];
  lastRunAt?: string;
}

export function LabPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchAcceptance({ signal: ctl.signal }).then(setResult);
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

  const catalog = (result.data ?? {}) as Catalog;
  const scenarios = catalog.scenarios ?? [];

  return (
    <PageFrame page={page} bundle={bundle}>
      {catalog.reason && (
        <div className="v1-banner" data-state="warn" role="status">
          {catalog.reason}
        </div>
      )}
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
        title="Acceptance scenario catalog"
        rows={[
          { key: "scenarios", value: scenarios.length },
          {
            key: "runner",
            value: catalog.runnerImplemented
              ? "in-process implemented"
              : "not implemented",
          },
          {
            key: "last in-process run",
            value: catalog.lastRunAt ?? "never",
            mono: true,
          },
        ]}
      />
      <div className="v4-row" style={{ marginBottom: 12 }}>
        <button
          type="button"
          className="button button-primary"
          data-testid="acc-run"
          disabled={busy}
          onClick={async () => {
            setBusy(true);
            setNote(null);
            const res = await client.runAcceptance();
            setBusy(false);
            if (res.ok) {
              setNote({
                tone: "ok",
                text: "In-process scenarios executed against production packages.",
              });
            } else {
              setNote({ tone: "bad", text: `Run refused: ${res.message}` });
            }
            const refreshed = await client.fetchAcceptance();
            setResult(refreshed);
          }}
        >
          {busy ? "Running…" : "Run local scenarios"}
        </button>
      </div>
      {(catalog.lastRun ?? []).length > 0 && (
        <div className="v1-tablewrap" style={{ marginBottom: 12 }}>
          <table className="v1-table">
            <thead>
              <tr>
                <th>Scenario (in-process)</th>
                <th>Outcome</th>
                <th>Detail</th>
              </tr>
            </thead>
            <tbody>
              {(catalog.lastRun ?? []).map((r) => (
                <tr key={r.id} data-testid={`acc-result-${r.id}`}>
                  <td className="v1-mono">{r.id}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={
                        r.outcome === "pass"
                          ? "good"
                          : r.outcome === "fail"
                            ? "bad"
                            : "warn"
                      }
                    >
                      {r.outcome}
                    </span>
                  </td>
                  <td>{r.reason || r.notes || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <div className="v1-tablewrap">
        <table className="v1-table">
          <thead>
            <tr>
              <th>Scenario</th>
              <th>Qualifies</th>
            </tr>
          </thead>
          <tbody>
            {scenarios.map((s) => (
              <tr key={s.id} data-testid={`acc-${s.id}`}>
                <td className="v1-mono">{s.id}</td>
                <td>{s.description}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="v1-subtle v1-fs-xs">
        The catalog is the canonical scenario list from the acceptance package.
        In-process scenarios qualify real component behaviour inside this build;
        OS/hardware scenarios (power loss, WAN replacement, storage exhaustion)
        stay skip until an isolated target is registered in the lab. This page
        never implies a run has happened without a timestamped result above.
      </p>
    </PageFrame>
  );
}
