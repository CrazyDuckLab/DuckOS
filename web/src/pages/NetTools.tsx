/**
 * DuckOS V1 — Network Tools / Capture (P088) page.
 *
 * Runs the bounded tool set (ping / dig / traceroute) through the
 * agent against an operator-supplied target; the stored job output
 * renders inline. Targets are validated against the canonical
 * host/address shape before any POST; refusals surface verbatim.
 * Packet capture is not exposed by this surface.
 */
import { useState } from "react";
import { APIClient } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface ToolJob {
  id?: string;
  status?: string;
  outputLines?: string[];
  truncated?: boolean;
  error?: string;
}

const TOOLS = [
  { tool: "ping", label: "Ping" },
  { tool: "dig", label: "DNS lookup (dig)" },
  { tool: "traceroute", label: "Traceroute" },
];

const targetPattern = /^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$/;

export function NetToolsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [tool, setTool] = useState("ping");
  const [target, setTarget] = useState("");
  const [busy, setBusy] = useState(false);
  const [job, setJob] = useState<ToolJob | null>(null);
  const [note, setNote] = useState<{
    tone: "ok" | "bad";
    text: string;
  } | null>(null);

  const run = async () => {
    setBusy(true);
    setNote(null);
    setJob(null);
    const res = await client.runNetTool(tool, target.trim());
    setBusy(false);
    if (res.ok) {
      setJob((res.data ?? {}) as ToolJob);
      setNote({ tone: "ok", text: `${tool} ${target.trim()} — completed.` });
    } else {
      setNote({ tone: "bad", text: `Refused: ${res.message}` });
    }
  };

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
      <h3 style={{ margin: "0 0 8px" }}>Run a bounded tool</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <select
          aria-label="Tool"
          value={tool}
          onChange={(e) => setTool(e.target.value)}
        >
          {TOOLS.map((t) => (
            <option key={t.tool} value={t.tool}>
              {t.label}
            </option>
          ))}
        </select>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 280 }}
          placeholder="Host or address"
          aria-label="Tool target"
          value={target}
          onChange={(e) => setTarget(e.target.value)}
        />
        <button
          type="button"
          className="button button-primary"
          data-testid="nettools-run"
          disabled={busy || !targetPattern.test(target.trim())}
          onClick={() => void run()}
        >
          {busy ? "Running…" : "Run"}
        </button>
      </div>

      {job && (
        <RuntimeEvidencePanel
          title="Result"
          rows={[
            { key: "job", value: job.id ?? "—", mono: true },
            { key: "status", value: job.status ?? "—" },
            {
              key: "lines",
              value: (job.outputLines ?? []).length,
            },
          ]}
        />
      )}
      {job?.truncated && (
        <div className="v1-banner" data-state="warn" role="status">
          Output was truncated at the storage bound.
        </div>
      )}
      {job && (
        <pre
          className="v1-mono v1-fs-xs"
          data-testid="nettools-output"
          style={{
            maxHeight: 420,
            overflow: "auto",
            whiteSpace: "pre-wrap",
            wordBreak: "break-all",
          }}
        >
          {(job.outputLines ?? []).join("\n") || job.error || "(empty)"}
        </pre>
      )}
      <p className="v1-subtle v1-fs-xs">
        Tools run inside the privileged agent with fixed arguments; the target
        is validated against the canonical host/address shape and never reaches
        a shell. Output is sanitized and bounded. Packet capture is not exposed
        by this surface.
      </p>
    </PageFrame>
  );
}
