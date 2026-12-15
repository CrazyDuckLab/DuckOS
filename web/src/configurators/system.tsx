/**
 * DuckOS V1 — System area configurators (P001–P006, P068–P081).
 *
 * Live:
 *  - P001 System Overview (summary, in Easy/Easy)
 *  - P002 Candidate (in Easy via store + Global Safe Apply dock)
 *  - P081 About / Build
 *
 * Stubs for the rest: history, dependencies, templates, users,
 * backup, updates, license, hardware, power, sites (covered in
 * services), provisioning, migrations, time, api, help, privacy,
 * webhooks.
 */
import { useEffect, useState, useCallback } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable, FilterBar } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { UnsupportedFeature } from "../components/UnsupportedFeature";

export function SitesLivePage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [query, setQuery] = useState("");
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchSites({ signal: ctl.signal }).then(setResult);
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

  // The real payload is sites.Status: {topology:{sites:[...]}, health:{...}}.
  const statusData = (result.data ?? {}) as {
    topology?: { sites?: Array<Record<string, unknown>> };
    health?: Record<string, string>;
    hasSites?: number;
  };
  const sites = (statusData.topology?.sites ?? []) as Array<{
    id?: string;
    name?: string;
    domain?: string;
    enabled?: boolean;
    listener?: { interfaceId?: string; port?: number; protocol?: string };
    target?: { host?: string; port?: number };
    tls?: { enabled?: boolean };
  }>;
  const health = statusData.health ?? {};
  const filtered = sites.filter(
    (s) =>
      !query ||
      `${s.name ?? s.domain ?? ""}`.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel rows={[{ key: "sites", value: sites.length }]} />
      <FilterBar value={query} onChange={setQuery} placeholder="Filter sites" />
      <DataTable
        rows={filtered}
        rowKey={(s, i) => String(s.id ?? s.name ?? i)}
        pageSize={20}
        emptyState="No sites configured."
        columns={[
          {
            key: "name",
            label: "Site",
            render: (s) => (
              <strong>
                {String(s.name ?? "—")}
                <div className="v1-mono v1-fs-xs">{String(s.domain ?? "")}</div>
              </strong>
            ),
          },
          {
            key: "listener",
            label: "Listener",
            mono: true,
            render: (s) =>
              `${s.listener?.protocol ?? "https"} · ${s.listener?.interfaceId ?? "—"}:${s.listener?.port ?? "—"}`,
          },
          {
            key: "target",
            label: "Backend",
            mono: true,
            render: (s) => `${s.target?.host ?? "—"}:${s.target?.port ?? "—"}`,
          },
          {
            key: "tls",
            label: "TLS",
            render: (s) => (
              <span
                className="v1-pill"
                data-state={s.tls?.enabled ? "good" : "muted"}
              >
                {s.tls?.enabled ? "on" : "off"}
              </span>
            ),
          },
          {
            key: "enabled",
            label: "Health",
            render: (s) => (
              <span
                className="v1-pill"
                data-state={
                  s.enabled
                    ? (health[s.id ?? ""] ?? "enabled") === "enabled"
                      ? "good"
                      : "warn"
                    : "muted"
                }
              >
                {s.enabled ? (health[s.id ?? ""] ?? "enabled") : "disabled"}
              </span>
            ),
          },
        ]}
      />
    </PageFrame>
  );
}

export function BackupPage({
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
  const load = useCallback(
    (ctl: AbortController) =>
      client
        .fetchBackup({ signal: ctl.signal, fallbackToMissing: true })
        .then(setResult),
    [client],
  );
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl);
    return () => ctl.abort();
  }, [load]);

  const [wizard, setWizard] = useState<{
    step: "idle" | "staged";
    id?: string;
    entries?: number;
    error?: string;
  }>({ step: "idle" });
  const [fileBusy, setFileBusy] = useState(false);

  const importEnvelope = async (file: File) => {
    setFileBusy(true);
    setNote(null);
    setWizard({ step: "idle" });
    try {
      const res = await client.importBackupEnvelope(await file.arrayBuffer());
      const body = ((res as { data?: unknown }).data ?? {}) as {
        id?: string;
        entries?: number;
        error?: { message?: string };
      };
      if (res.ok && body.id) {
        setWizard({ step: "staged", id: body.id, entries: body.entries });
        setNote({
          tone: "warn",
          text: "Envelope verified and staged. Review, then run recovery.",
        });
      } else {
        setWizard({
          step: "idle",
          error: body.error?.message ?? "import refused",
        });
        setNote({
          tone: "bad",
          text: `Import refused: ${body.error?.message ?? "see the router logs"}`,
        });
      }
    } finally {
      setFileBusy(false);
    }
  };

  const runRecovery = async () => {
    if (!wizard.id) return;
    setBusy("recover");
    setNote(null);
    const res = await client.recoverFromBackup({
      id: wizard.id,
      backupId: "operator-restore",
      backupRoot: "/var/lib/duckos-agent/backup-staging/extracted",
      liveRoot: "/var/lib/duckos/config",
      selectedKeys: [],
    });
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      error?: { message?: string };
    };
    setBusy("");
    if (res.ok && body.status === "restored") {
      setWizard({ step: "idle" });
      setNote({
        tone: "ok",
        text: "Recovery committed. The durable journal records the outcome.",
      });
    } else {
      setNote({
        tone: "bad",
        text: `Recovery failed: ${body.error?.message ?? "the previous state is intact"}`,
      });
    }
    await load(new AbortController());
  };

  const exportNow = async () => {
    setBusy("export");
    setNote(null);
    const res = await client.createBackup();
    const body = ((res as { data?: unknown }).data ?? {}) as {
      error?: { message?: string };
    };
    setBusy("");
    if (res.ok) {
      setNote({ tone: "ok", text: "Backup created and stored on the router." });
    } else {
      setNote({
        tone: "bad",
        text: `Export refused: ${body.error?.message ?? "see the router logs"}`,
      });
    }
    await load(new AbortController());
  };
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

  const backups = ((result.data as { backups?: Array<Record<string, unknown>> })
    .backups ?? []) as Array<Record<string, unknown>>;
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
        rows={[{ key: "backups", value: backups.length }]}
      />
      <div className="v4-row" style={{ marginBottom: 12 }}>
        <button
          type="button"
          className="button button-primary"
          disabled={busy !== ""}
          onClick={exportNow}
        >
          {busy === "export" ? "Exporting…" : "Create backup"}
        </button>
        <label
          className="button"
          style={{ cursor: fileBusy ? "wait" : "pointer" }}
        >
          {fileBusy ? "Verifying…" : "Import envelope…"}
          <input
            type="file"
            accept=".duckbk,application/octet-stream"
            style={{ display: "none" }}
            disabled={fileBusy || busy !== ""}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void importEnvelope(f);
              e.target.value = "";
            }}
          />
        </label>
      </div>

      {wizard.step === "staged" && (
        <div className="v1-banner" data-state="warn" role="alert">
          <strong>Restore wizard.</strong> {wizard.entries} verified entries
          staged (id {wizard.id}). Recovery replaces the selected live state
          domains from this archive; the master key never travels in backups, so
          secrets re-materialise from the vault at apply time.
          <div className="v4-row" style={{ marginTop: 8 }}>
            <button
              type="button"
              className="button button-primary"
              disabled={busy !== ""}
              onClick={runRecovery}
            >
              {busy === "recover" ? "Recovering…" : "Run recovery"}
            </button>
            <button
              type="button"
              className="button"
              disabled={busy !== ""}
              onClick={() => setWizard({ step: "idle" })}
            >
              Cancel
            </button>
          </div>
        </div>
      )}
      <DataTable
        rows={backups}
        rowKey={(b, i) => String(b.id ?? b.createdAt ?? i)}
        pageSize={20}
        emptyState="No backups on file."
        columns={[
          {
            key: "id",
            label: "Backup",
            mono: true,
            render: (b) => <strong>{String(b.id ?? "—")}</strong>,
          },
          {
            key: "createdAt",
            label: "Created",
            render: (b) => String(b.createdAt ?? "—"),
          },
          {
            key: "verified",
            label: "Verified",
            render: (b) => (
              <span
                className="v1-pill"
                data-state={b.verified ? "good" : "warn"}
              >
                {b.verified ? "verified" : "unverified"}
              </span>
            ),
          },
          {
            key: "size",
            label: "Size",
            mono: true,
            numeric: true,
            render: (b) => String(b.size ?? "—"),
          },
          {
            key: "download",
            label: "Envelope",
            render: (b) =>
              b.id ? (
                <a
                  className="v1-link"
                  href={client.backupDownloadURL(String(b.id))}
                  download
                >
                  download
                </a>
              ) : null,
          },
        ]}
      />
      <p className="v1-subtle v1-fs-xs">
        Restores are routed through the privileged agent only. The dashboard
        surfaces the existing public API and never invents restore actions.
      </p>
    </PageFrame>
  );
}

/* OTA updates (P069): the real upgrade chain — status snapshot,
 * signed-package staging, health-verified activation, rollback.
 * Every action talks to the existing /api/v1/upgrade* endpoints and
 * relays the agent's own refusal reason (invalid signature,
 * downgrade guard, missing candidate) verbatim. The activation
 * health provider is deliberately fail-closed on the agent side, so
 * a refused activation is an honest, expected outcome this page
 * reports without inventing success. */
export function OtaUpdatesPage({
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
  const [confirmAction, setConfirmAction] = useState<
    "activate" | "rollback" | null
  >(null);
  const [rollbackReason, setRollbackReason] = useState("");
  const [release, setRelease] = useState({ id: "", version: "", arch: "" });
  const [fileBusy, setFileBusy] = useState(false);

  const load = useCallback(
    (ctl: AbortController) =>
      client
        .fetchUpgrade({ signal: ctl.signal, fallbackToMissing: true })
        .then(setResult),
    [client],
  );
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl);
    return () => ctl.abort();
  }, [load]);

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

  const status = (result.data ?? {}) as {
    currentRelease?: string;
    currentVersion?: string;
    candidateRelease?: string;
    candidateVersion?: string;
    previousRelease?: string;
    previousVersion?: string;
    healthcheck?: string;
    healthy?: boolean;
    notes?: string[];
  };

  const stagePackage = async (file: File) => {
    if (!release.id.trim() || !release.version.trim() || !release.arch.trim()) {
      setNote({
        tone: "bad",
        text: "Staging requires release id, version and architecture.",
      });
      return;
    }
    setFileBusy(true);
    setNote(null);
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = "";
      const chunk = 0x8000;
      for (let i = 0; i < bytes.length; i += chunk) {
        binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
      }
      setBusy("stage");
      const res = await client.upgradeStage({
        operator: "dashboard",
        channel: "stable",
        releaseId: release.id.trim(),
        releaseVersion: release.version.trim(),
        releaseArch: release.arch.trim(),
        payloadBase64: btoa(binary),
      });
      if (res.ok) {
        setNote({
          tone: "ok",
          text: "Package staged. The orchestrator verified the signature before any disk write.",
        });
      } else {
        setNote({ tone: "bad", text: `Stage refused: ${res.message}` });
      }
    } finally {
      setFileBusy(false);
      setBusy("");
      await load(new AbortController());
    }
  };

  const runActivate = async () => {
    setBusy("activate");
    setNote(null);
    setConfirmAction(null);
    try {
      const res = await client.upgradeActivate({});
      if (res.ok) {
        setNote({
          tone: "ok",
          text: "Candidate activated and health-verified.",
        });
      } else {
        setNote({ tone: "bad", text: `Activation refused: ${res.message}` });
      }
    } finally {
      setBusy("");
      await load(new AbortController());
    }
  };

  const runRollback = async () => {
    setBusy("rollback");
    setNote(null);
    setConfirmAction(null);
    try {
      const res = await client.upgradeRollback({
        reason: rollbackReason.trim(),
      });
      if (res.ok) {
        setNote({
          tone: "ok",
          text: "Previous release promoted back to active.",
        });
      } else {
        setNote({ tone: "bad", text: `Rollback refused: ${res.message}` });
      }
    } finally {
      setBusy("");
      await load(new AbortController());
    }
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
        title="Upgrade status"
        rows={[
          { key: "current", value: status.currentRelease ?? "—", mono: true },
          {
            key: "candidate",
            value: status.candidateRelease ?? "—",
            mono: true,
          },
          { key: "previous", value: status.previousRelease ?? "—", mono: true },
          { key: "last check", value: status.healthcheck ?? "—" },
          {
            key: "healthy",
            value: (
              <span
                className="v1-pill"
                data-state={status.healthy ? "good" : "warn"}
              >
                {status.healthy ? "health-passed" : "not verified"}
              </span>
            ),
          },
        ]}
      />
      {(status.notes ?? []).length > 0 && (
        <ul className="v1-subtle v1-fs-xs">
          {(status.notes ?? []).map((n, i) => (
            <li key={i}>{n}</li>
          ))}
        </ul>
      )}

      {status.candidateRelease ? (
        <div className="v1-banner" data-state="warn" role="alert">
          <strong>Candidate {status.candidateRelease}</strong> is staged.
          Activation runs the bounded health checks; on failure the orchestrator
          keeps the current release active.
          <div className="v4-row" style={{ marginTop: 8 }}>
            <button
              type="button"
              className="button button-primary"
              data-testid="ota-activate"
              disabled={busy !== ""}
              onClick={() =>
                confirmAction === "activate"
                  ? void runActivate()
                  : setConfirmAction("activate")
              }
            >
              {busy === "activate"
                ? "Activating…"
                : confirmAction === "activate"
                  ? "Confirm activation"
                  : "Activate candidate"}
            </button>
            {confirmAction === "activate" && (
              <button
                type="button"
                className="button"
                disabled={busy !== ""}
                onClick={() => setConfirmAction(null)}
              >
                Cancel
              </button>
            )}
          </div>
        </div>
      ) : null}

      {status.previousRelease ? (
        <div className="v1-banner" data-state="warn" role="status">
          <strong>Previous release {status.previousRelease}</strong> is retained
          for rollback. Rollback promotes it back to active.
          <div className="v4-row" style={{ marginTop: 8 }}>
            <input
              className="v1-input"
              style={{ maxWidth: 320 }}
              placeholder="Reason (optional)"
              aria-label="Rollback reason"
              value={rollbackReason}
              onChange={(e) => setRollbackReason(e.target.value)}
            />
            <button
              type="button"
              className="button"
              data-testid="ota-rollback"
              disabled={busy !== ""}
              onClick={() =>
                confirmAction === "rollback"
                  ? void runRollback()
                  : setConfirmAction("rollback")
              }
            >
              {busy === "rollback"
                ? "Rolling back…"
                : confirmAction === "rollback"
                  ? "Confirm rollback"
                  : "Roll back"}
            </button>
            {confirmAction === "rollback" && (
              <button
                type="button"
                className="button"
                disabled={busy !== ""}
                onClick={() => setConfirmAction(null)}
              >
                Cancel
              </button>
            )}
          </div>
        </div>
      ) : null}

      <h3 style={{ margin: "18px 0 8px" }}>Stage a signed package</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 220 }}
          placeholder="Release id"
          aria-label="Release id"
          value={release.id}
          onChange={(e) => setRelease({ ...release, id: e.target.value })}
        />
        <input
          className="v1-input"
          style={{ maxWidth: 160 }}
          placeholder="Version"
          aria-label="Release version"
          value={release.version}
          onChange={(e) => setRelease({ ...release, version: e.target.value })}
        />
        <input
          className="v1-input"
          style={{ maxWidth: 240 }}
          placeholder="Architecture (amd64 / arm64 / arm)"
          aria-label="Release architecture"
          value={release.arch}
          onChange={(e) => setRelease({ ...release, arch: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <label
          className="button"
          style={{ cursor: fileBusy ? "wait" : "pointer" }}
        >
          {fileBusy ? "Staging…" : "Choose .duck package…"}
          <input
            type="file"
            accept=".duck,application/octet-stream"
            style={{ display: "none" }}
            disabled={fileBusy || busy !== ""}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void stagePackage(f);
              e.target.value = "";
            }}
          />
        </label>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Staging verifies the Ed25519 signature against the agent key ring before
        any disk write; a refused package never persists. Activation and
        rollback require an explicit confirm click.
      </p>
    </PageFrame>
  );
}

/* Audit (P085): a read-only viewer over the real config journal —
 * /api/v1/config/status carries the current revision, the bounded
 * revision history and the safe-apply outcomes. Only the identifiers
 * and timestamps the journal itself records are shown; this page adds
 * nothing (no actor/reason attribution — the API contract does not
 * provide it and the audit invariant forbids fabricating it). */
export function AuditPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchConfigStatus({ signal: ctl.signal, fallbackToMissing: true })
      .then(setResult);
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

  const data = (result.data ?? {}) as {
    current?: { id?: string; createdAt?: string };
    history?: Array<{ id?: string; createdAt?: string }>;
    outcomes?: Array<{
      transactionId?: string;
      result?: string;
      completedAt?: string;
    }>;
    pending?: {
      id?: string;
      phase?: string;
      deadline?: string;
      supportedActions?: string[];
    };
  };
  const history = data.history ?? [];
  const outcomes = data.outcomes ?? [];
  const pending = data.pending ?? null;
  const t = (k: keyof Messages["configHistory"]) => bundle.configHistory[k];

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title={t("title")}
        rows={[
          {
            key: pending ? "pending transaction" : "pending",
            value: pending
              ? `${pending.id ?? "—"} · ${pending.phase ?? "—"}${
                  pending.supportedActions?.length
                    ? ` · allowed: ${pending.supportedActions.join(", ")}`
                    : ""
                }`
              : "—",
            mono: true,
          },
          { key: t("colRevision"), value: data.current?.id ?? "—", mono: true },
          { key: t("colWhen"), value: data.current?.createdAt ?? "—" },
        ]}
      />

      <div className="v1-card">
        <div className="card-head">
          <h3>{t("colRevision")}</h3>
          <span className="meta">{history.length}</span>
        </div>
        {history.length === 0 ? (
          <p className="v1-mute">{t("empty")}</p>
        ) : (
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>{t("colRevision")}</th>
                  <th>{t("colWhen")}</th>
                </tr>
              </thead>
              <tbody>
                {history.slice(0, 50).map((r, i) => (
                  <tr key={r.id ?? i}>
                    <td className="v1-mono">{r.id ?? "—"}</td>
                    <td>{r.createdAt ?? "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="v1-card">
        <div className="card-head">
          <h3>{t("colOutcome")}</h3>
          <span className="meta">{outcomes.length}</span>
        </div>
        {outcomes.length === 0 ? (
          <p className="v1-mute">{t("empty")}</p>
        ) : (
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>{t("colTx")}</th>
                  <th>{t("colOutcome")}</th>
                  <th>{t("colWhen")}</th>
                </tr>
              </thead>
              <tbody>
                {outcomes.slice(0, 50).map((o, i) => (
                  <tr key={o.transactionId ?? i}>
                    <td className="v1-mono">{o.transactionId ?? "—"}</td>
                    <td>
                      <span
                        className="v1-pill"
                        data-state={o.result === "committed" ? "good" : "warn"}
                      >
                        {o.result ?? "unknown"}
                      </span>
                    </td>
                    <td>{o.completedAt ?? "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
      <p className="v1-subtle v1-fs-xs">
        Read-only over the privileged agent's journal. The journal records
        identifiers and timestamps only; identity attribution is not part of the
        config status contract.
      </p>
    </PageFrame>
  );
}

export function UpsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchUps({ signal: ctl.signal, fallbackToMissing: true })
      .then(setResult);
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
  const ups = (
    result.data && typeof result.data === "object" ? result.data : {}
  ) as Record<string, unknown>;
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "mains", value: String(ups.mains ?? "—") },
          { key: "battery", value: String(ups.battery ?? "—") },
          { key: "runtime", value: String(ups.runtime ?? "—") },
        ]}
      />
      <pre className="v1-code">{JSON.stringify(ups, null, 2)}</pre>
    </PageFrame>
  );
}

export function UsersPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchAuthMe({ signal: ctl.signal, fallbackToMissing: true })
      .then(setResult);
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
  return (
    <PageFrame page={page} bundle={bundle}>
      <p className="v1-mute v1-fs-sm">
        The Users and Roles view shows the currently-authenticated user via
        /api/v1/auth/me. A typed users list endpoint is part of the design and
        tracked under docs/ui/BACKEND_INTEGRATION_GAPS.md.
      </p>
      <pre className="v1-code">{JSON.stringify(result.data, null, 2)}</pre>
    </PageFrame>
  );
}

export const SystemSubareaSpecs: Record<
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
  P003: {
    endpoint: "/api/v1/revision",
    columns: [
      { key: "revision", label: "Revision" },
      { key: "actor", label: "Actor" },
      { key: "changed", label: "Changed" },
      { key: "result", label: "Result" },
    ],
  },
  P004: {
    endpoint: "/api/v1/objects",
    columns: [
      { key: "object", label: "Object" },
      { key: "owner", label: "Owner" },
      { key: "dependents", label: "Dependents" },
    ],
  },
  P005: {
    endpoint: "/api/v1/templates",
    columns: [
      { key: "template", label: "Template" },
      { key: "target", label: "Target" },
      { key: "parameters", label: "Parameters" },
    ],
  },
  P068: {
    endpoint: "/api/v1/backup",
    columns: [
      { key: "id", label: "Backup" },
      { key: "size", label: "Size" },
      { key: "verified", label: "Verified" },
    ],
  },
  P069: {
    endpoint: "/api/v1/upgrade",
    columns: [
      { key: "release", label: "Release" },
      { key: "size", label: "Size" },
      { key: "impact", label: "Impact" },
    ],
  },
  P070: {
    endpoint: "/api/v1/license",
    columns: [
      { key: "field", label: "Field" },
      { key: "value", label: "Value" },
    ],
  },
  P071: {
    endpoint: "/api/v1/hardware",
    columns: [
      { key: "component", label: "Component" },
      { key: "value", label: "Value" },
      { key: "state", label: "State" },
    ],
  },
  P072: {
    endpoint: "/api/v1/ups",
    columns: [
      { key: "property", label: "Property" },
      { key: "value", label: "Value" },
      { key: "state", label: "State" },
    ],
  },
  P074: {
    endpoint: "/api/v1/ztp",
    columns: [
      { key: "device", label: "Device" },
      { key: "state", label: "State" },
      { key: "result", label: "Result" },
    ],
  },
  P075: {
    endpoint: "/api/v1/migrate",
    columns: [
      { key: "migration", label: "Migration" },
      { key: "stage", label: "Stage" },
      { key: "result", label: "Result" },
    ],
  },
  P076: {
    endpoint: "/api/v1/time",
    columns: [
      { key: "source", label: "Source" },
      { key: "offset", label: "Offset" },
      { key: "trust", label: "Trust" },
    ],
  },
  P077: {
    endpoint: "/api/v1/api-surface",
    columns: [
      { key: "endpoint", label: "Endpoint" },
      { key: "method", label: "Method" },
      { key: "schema", label: "Schema" },
    ],
  },
  P078: {
    endpoint: "/api/v1/migration-help",
    columns: [
      { key: "migration", label: "Migration" },
      { key: "recommendation", label: "Recommendation" },
      { key: "risk", label: "Risk" },
    ],
  },
  P079: {
    endpoint: "/api/v1/privacy",
    columns: [
      { key: "destination", label: "Destination" },
      { key: "purpose", label: "Purpose" },
      { key: "status", label: "Status" },
    ],
  },
  P080: {
    endpoint: "/api/v1/webhooks",
    columns: [
      { key: "target", label: "Target" },
      { key: "events", label: "Events" },
      { key: "last_delivery", label: "Last delivery" },
    ],
  },
};

export function SystemSubareaStub({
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
      blocker="This system area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}
