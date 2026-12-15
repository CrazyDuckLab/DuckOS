/**
 * DuckOS V1 — Migrations (P075) page.
 *
 * Uploads a source router configuration through the canonical
 * /api/v1/migrate analysis and renders the returned plan. Analysis
 * is read-only: the source file is never applied. Honest refusals
 * from the engine surface verbatim.
 */
import { useState } from "react";
import { APIClient } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface MigrationItem {
  line?: number;
  section?: string;
  raw?: string;
  intent?: string;
  status?: string;
  target?: string;
  note?: string;
}

interface MigratePlan {
  source?: { filename?: string; format?: string };
  format?: string;
  confidence?: string;
  items?: MigrationItem[];
  notes?: string[];
}

export function MigrationsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [busy, setBusy] = useState(false);
  const [plan, setPlan] = useState<MigratePlan | null>(null);
  const [note, setNote] = useState<{
    tone: "ok" | "bad";
    text: string;
  } | null>(null);
  const [filename, setFilename] = useState("");

  const analyze = async (file: File) => {
    setBusy(true);
    setNote(null);
    setPlan(null);
    const res = await client.migrate(await file.arrayBuffer(), {
      headers: {
        "X-DuckOS-Migrate-Filename": file.name,
        "X-DuckOS-Migrate-Format": "auto",
      } as never,
    });
    setBusy(false);
    setFilename(file.name);
    if (res.ok) {
      setPlan((res.data ?? {}) as MigratePlan);
      setNote({ tone: "ok", text: "Migration analysis completed." });
    } else {
      setNote({ tone: "bad", text: `Analysis refused: ${res.message}` });
    }
  };

  const items = plan?.items ?? [];
  return (
    <PageFrame page={page} bundle={bundle}>
      {note && (
        <div
          className="v1-banner"
          data-state={note.tone === "ok" ? "good" : "bad"}
          role="status"
        >
          {note.text}
        </div>
      )}
      <RuntimeEvidencePanel
        title="Migration analysis"
        rows={[
          {
            key: "source",
            value: plan?.source?.filename ?? filename ?? "—",
            mono: true,
          },
          { key: "format", value: String(plan?.format ?? "—"), mono: true },
          { key: "confidence", value: String(plan?.confidence ?? "—") },
          { key: "items", value: items.length },
        ]}
      />
      <div className="v4-row">
        <label className="button" style={{ cursor: busy ? "wait" : "pointer" }}>
          {busy ? "Analyzing…" : "Choose source config…"}
          <input
            type="file"
            accept=".conf,.txt,.json,.xml,.tar,.gz,application/octet-stream"
            style={{ display: "none" }}
            disabled={busy}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void analyze(f);
              e.target.value = "";
            }}
          />
        </label>
      </div>

      {items.length > 0 && (
        <div className="v1-tablewrap" style={{ marginTop: 12 }}>
          <table className="v1-table">
            <thead>
              <tr>
                <th>Line</th>
                <th>Intent</th>
                <th>Status</th>
                <th>Target</th>
                <th>Raw</th>
              </tr>
            </thead>
            <tbody>
              {items.map((it, i) => (
                <tr key={i} data-testid={`migrate-item-${i}`}>
                  <td>{it.line ?? "—"}</td>
                  <td>{it.intent ?? "—"}</td>
                  <td>{it.status ?? "—"}</td>
                  <td className="v1-mono">{it.target ?? "—"}</td>
                  <td className="v1-mono v1-fs-xs">{it.raw ?? "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {(plan?.notes ?? []).length > 0 && (
        <ul className="v1-subtle v1-fs-xs">
          {(plan?.notes ?? []).map((w, i) => (
            <li key={i}>{w}</li>
          ))}
        </ul>
      )}
      <p className="v1-subtle v1-fs-xs">
        Analysis is read-only: the source configuration is parsed into a
        migration plan and never applied. Applying the plan goes through the
        canonical Safe Apply objects, step by step.
      </p>
    </PageFrame>
  );
}
