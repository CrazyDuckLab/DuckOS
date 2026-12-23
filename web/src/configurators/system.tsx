/**
 * DuckOS V1 — System area configurators (P001–P006, P068–P081).
 *
 * Live:
 *  - P001 System Overview (summary, in Easy/Easy)
 *  - P002 Candidate (in Easy via store + Global Safe Apply dock)
 *  - P069 Signed updates and rollback
 *  - P081 About / Build
 *
 * Stubs for the rest: history, dependencies, templates, users,
 * backup, license, hardware, power, sites (covered in
 * services), provisioning, migrations, time, api, help, privacy,
 * webhooks.
 */
import { useEffect, useState, useCallback, useRef } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { useLocale } from "../i18n/useLocale";
import { updateMessages, type UpdateMessage } from "../i18n/updates";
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

/* The independent updater acknowledges work before it restarts the API.
 * Keep that acknowledgement visible even if the next status read fails. */
export function OtaUpdatesPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const copy = updateMessages[useLocale()];
  const fileInput = useRef<HTMLInputElement>(null);
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [build, setBuild] = useState<{
    version: string;
    commit: string;
  } | null>(null);
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{
    tone: "good" | "warn" | "bad";
    message: UpdateMessage;
    detail?: string;
    target?: string;
  } | null>(null);
  const [confirmAction, setConfirmAction] = useState<
    "activate" | "rollback" | null
  >(null);
  const [rollbackReason, setRollbackReason] = useState("");
  const [release, setRelease] = useState({ id: "", version: "", arch: "" });

  const load = useCallback(
    async (ctl: AbortController) => {
      const options = { signal: ctl.signal, fallbackToMissing: true };
      const [upgrade, ready] = await Promise.all([
        client.fetchUpgrade(options),
        client.fetchReady(options),
      ]);
      if (ctl.signal.aborted) return;
      setResult(upgrade);
      const live =
        ready.ok && ready.data?.status === "ready" ? ready.data : null;
      setBuild(
        live &&
          typeof live.buildVersion === "string" &&
          typeof live.buildCommit === "string" &&
          live.buildVersion &&
          live.buildCommit
          ? { version: live.buildVersion, commit: live.buildCommit }
          : null,
      );
    },
    [client],
  );
  useEffect(() => {
    const ctl = new AbortController();
    void load(ctl);
    return () => ctl.abort();
  }, [load]);

  async function refresh() {
    setConfirmAction(null);
    setBusy("refresh");
    try {
      await load(new AbortController());
    } finally {
      setBusy("");
    }
  }

  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );

  const status = (result.ok ? (result.data ?? {}) : {}) as {
    currentRelease?: string;
    currentVersion?: string;
    candidateRelease?: string;
    previousRelease?: string;
    healthcheck?: string;
    healthy?: boolean;
    notes?: string[];
  };
  // Older supervisors omit currentVersion. Official packages use the
  // release tag as their ID, so a stale /ready still has to fail closed.
  const selectedVersion =
    status.currentVersion ||
    (/^v\d+\.\d+\.\d+$/.test(status.currentRelease ?? "")
      ? status.currentRelease
      : undefined);
  const matchesLiveBuild =
    !!build && (!selectedVersion || build.version === selectedVersion);
  const waiting =
    !!note?.target &&
    (status.currentRelease !== note.target ||
      status.healthy !== true ||
      !matchesLiveBuild);
  const disabled = busy !== "" || waiting;

  const verified =
    !waiting &&
    !!status.currentRelease &&
    status.healthy === true &&
    matchesLiveBuild;
  const tools = (
    <button
      type="button"
      className="button"
      onClick={() => void refresh()}
      disabled={!!busy}
    >
      {copy.refresh}
    </button>
  );
  const notice = note && (!note.target || waiting) && (
    <div className="v1-banner ota-notice" data-state={note.tone} role="status">
      {copy[note.message]}
      {note.detail && ": " + note.detail}
      {note.target && <p>{copy.wait}</p>}
    </div>
  );

  if (!result.ok)
    return (
      <PageFrame page={page} bundle={bundle} headerTools={tools}>
        {notice}
        <StatePanel
          state={result.reason === "missing" ? "missing-contract" : "error"}
          body={result.reason === "unauthorized" ? copy.signIn : result.message}
        />
      </PageFrame>
    );

  // A 2xx alone is not evidence that the requested transition finished.
  function report(
    res: FetchResult<unknown>,
    expected: "activated" | "rolled-back" | "staged",
    target?: string,
  ) {
    if (!res.ok) {
      if (res.reason === "network") {
        setNote({ tone: "warn", message: "unknown" });
        return;
      }
      setNote({
        tone: "bad",
        message:
          expected === "activated"
            ? "activationRefused"
            : expected === "rolled-back"
              ? "rollbackRefused"
              : "stageRefused",
        detail: res.message,
      });
      return;
    }
    const result = (res.data as { result?: unknown } | null)?.result;
    if (result === expected) {
      setNote({
        tone: "good",
        message: expected === "rolled-back" ? "rolledBack" : expected,
      });
    } else if (result === "accepted" && target) {
      setNote({
        tone: "warn",
        message:
          expected === "activated" ? "activationAccepted" : "rollbackAccepted",
        target,
      });
    } else {
      setNote({ tone: "warn", message: "unknown" });
    }
  }

  async function stagePackage(file: File) {
    const metadata = {
      operator: "dashboard",
      channel: "stable",
      releaseId: release.id.trim(),
      releaseVersion: release.version.trim(),
      releaseArch: release.arch.trim(),
      payloadBase64: "",
    };
    if (
      !metadata.releaseId ||
      !metadata.releaseVersion ||
      !metadata.releaseArch
    ) {
      setNote({ tone: "bad", message: "incomplete" });
      return;
    }
    // The 64 MiB request cap includes JSON framing and base64 expansion.
    const size =
      new TextEncoder().encode(JSON.stringify(metadata)).length +
      4 * Math.ceil(file.size / 3);
    if (!/\.duck$/i.test(file.name) || !file.size || size > 64 * 1024 * 1024) {
      setNote({ tone: "bad", message: "invalidFile" });
      return;
    }
    setConfirmAction(null);
    setBusy("stage");
    setNote(null);
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = "";
      const chunk = 0x8000;
      for (let i = 0; i < bytes.length; i += chunk) {
        binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
      }
      metadata.payloadBase64 = btoa(binary);
    } catch {
      setBusy("");
      setNote({ tone: "bad", message: "readFailed" });
      return;
    }
    report(await client.upgradeStage(metadata), "staged");
    await refresh();
  }

  async function runTransition(action: "activate" | "rollback") {
    setBusy(action);
    setNote(null);
    setConfirmAction(null);
    if (action === "activate") {
      report(
        await client.upgradeActivate({}),
        "activated",
        status.candidateRelease,
      );
    } else {
      report(
        await client.upgradeRollback({ reason: rollbackReason.trim() }),
        "rolled-back",
        status.previousRelease,
      );
    }
    await refresh();
  }

  return (
    <PageFrame page={page} bundle={bundle} headerTools={tools}>
      <div className="ota-updates">
        {notice}
        <RuntimeEvidencePanel
          title={copy.status}
          rows={[
            {
              key: copy.current,
              value: status.currentRelease || "—",
              mono: true,
            },
            { key: copy.version, value: build?.version || "—", mono: true },
            { key: copy.commit, value: build?.commit || "—", mono: true },
            {
              key: copy.candidate,
              value: status.candidateRelease || "—",
              mono: true,
            },
            {
              key: copy.previous,
              value: status.previousRelease || "—",
              mono: true,
            },
            { key: copy.lastCheck, value: status.healthcheck || "—" },
            {
              key: copy.health,
              value: (
                <span
                  className="v1-pill"
                  data-state={verified ? "good" : "warn"}
                >
                  {verified ? copy.healthy : copy.unverified}
                </span>
              ),
            },
          ]}
        />
        {status.notes?.some(Boolean) && (
          <ul className="v1-subtle v1-fs-xs">
            {status.notes.filter(Boolean).map((n, i) => (
              <li key={i}>{n}</li>
            ))}
          </ul>
        )}
        {status.candidateRelease ? (
          <div className="v1-banner" data-state="warn" role="alert">
            <strong>
              {copy.candidate} {status.candidateRelease}
            </strong>{" "}
            {!waiting && copy.stagedHint}
            <div className="v4-row" style={{ marginTop: 8 }}>
              <button
                type="button"
                className="button button-primary"
                data-testid="ota-activate"
                disabled={disabled}
                onClick={() =>
                  confirmAction === "activate"
                    ? void runTransition("activate")
                    : setConfirmAction("activate")
                }
              >
                {busy === "activate"
                  ? copy.activating
                  : confirmAction === "activate"
                    ? copy.confirmActivation
                    : copy.activate}
              </button>
              {confirmAction === "activate" && (
                <button
                  type="button"
                  className="button"
                  disabled={disabled}
                  onClick={() => setConfirmAction(null)}
                >
                  {copy.cancel}
                </button>
              )}
            </div>
          </div>
        ) : null}

        {status.previousRelease ? (
          <div className="v1-banner" data-state="warn">
            <strong>
              {copy.previous} {status.previousRelease}
            </strong>{" "}
            {!waiting && copy.rollbackHint}
            <div className="v4-row" style={{ marginTop: 8 }}>
              <input
                className="v1-input"
                style={{ maxWidth: 320 }}
                placeholder={copy.optional}
                aria-label={copy.reason}
                value={rollbackReason}
                onChange={(e) => setRollbackReason(e.target.value)}
              />
              <button
                type="button"
                className="button"
                data-testid="ota-rollback"
                disabled={disabled}
                onClick={() =>
                  confirmAction === "rollback"
                    ? void runTransition("rollback")
                    : setConfirmAction("rollback")
                }
              >
                {busy === "rollback"
                  ? copy.rollingBack
                  : confirmAction === "rollback"
                    ? copy.confirmRollback
                    : copy.rollback}
              </button>
              {confirmAction === "rollback" && (
                <button
                  type="button"
                  className="button"
                  disabled={disabled}
                  onClick={() => setConfirmAction(null)}
                >
                  {copy.cancel}
                </button>
              )}
            </div>
          </div>
        ) : null}

        <h3>{copy.stage}</h3>
        <p className="v1-subtle v1-fs-sm">
          {copy.guide}{" "}
          <a
            href="https://github.com/CrazyDuckLab/DuckOS/releases"
            target="_blank"
            rel="noopener noreferrer"
          >
            GitHub Releases
          </a>
        </p>
        <p className="v1-subtle v1-fs-sm">{copy.metadata}</p>
        <div className="v4-row" style={{ marginBottom: 8 }}>
          <input
            className="v1-input v1-mono"
            style={{ maxWidth: 240 }}
            placeholder={copy.id}
            aria-label={copy.id}
            value={release.id}
            onChange={(e) => setRelease({ ...release, id: e.target.value })}
          />
          <input
            className="v1-input"
            style={{ maxWidth: 180 }}
            placeholder={copy.releaseVersion}
            aria-label={copy.releaseVersion}
            value={release.version}
            onChange={(e) =>
              setRelease({ ...release, version: e.target.value })
            }
          />
          <input
            className="v1-input"
            style={{ maxWidth: 240 }}
            placeholder="amd64 / arm64 / arm"
            aria-label={copy.architecture}
            value={release.arch}
            onChange={(e) => setRelease({ ...release, arch: e.target.value })}
          />
        </div>
        <div className="v4-row">
          <button
            type="button"
            className="button"
            disabled={disabled}
            onClick={() => fileInput.current?.click()}
          >
            {busy === "stage" ? copy.staging : copy.choose}
          </button>
          <input
            ref={fileInput}
            type="file"
            accept=".duck,application/octet-stream"
            style={{ display: "none" }}
            disabled={disabled}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) void stagePackage(f);
              e.target.value = "";
            }}
          />
        </div>
      </div>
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
