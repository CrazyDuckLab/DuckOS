import { useLocale } from "../i18n/useLocale";
import { uiLabel } from "../i18n/v4-strings";
/**
 * DuckOS V1 — Time and Clock (P076) page.
 *
 * Live chronometry status from the agent (timedatectl projection +
 * the effective NTP server list) and a validated configuration form:
 * timezone from the real zone database, NTP toggle with a bounded
 * server list. Refusals surface the agent's reason verbatim.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface TimeStatus {
  timezone?: string;
  ntpActive?: boolean;
  synchronized?: boolean;
  ntpOk?: boolean;
  reason?: string;
  servers?: string[];
  managedServers?: string[];
  now?: string;
}

const serverPattern = /^[a-zA-Z0-9]([a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?$/;

export function TimePage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const locale = useLocale();
  const label = (key: string) => uiLabel(locale, key);
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const [form, setForm] = useState({
    timezone: "",
    ntp: true,
    servers: "",
  });

  const load = (signal?: AbortSignal) =>
    client.fetchTime({ signal }).then(setResult);
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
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

  const st = (result.data ?? {}) as TimeStatus;
  const servers = form.servers
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  const formValid =
    /^([a-zA-Z0-9_\-+/.]+)$/.test(form.timezone.trim()) &&
    (!form.ntp ||
      (servers.length > 0 &&
        servers.length <= 5 &&
        servers.every((s) => serverPattern.test(s))));

  const apply = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.applyTimeConfig({
      timezone: form.timezone.trim(),
      ntp: form.ntp,
      servers,
    });
    setBusy(false);
    if (res.ok) {
      setNote({
        tone: "ok",
        text: label("Time configuration applied by the agent."),
      });
      setForm({ timezone: "", ntp: true, servers: "" });
    } else {
      setNote({ tone: "bad", text: `${label("Refused")}: ${res.message}` });
    }
    await load();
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
      {!st.timezone && !st.reason && <StatePanel state="loading" />}
      <RuntimeEvidencePanel
        title={label("System clock")}
        rows={[
          { key: "Timezone", value: st.timezone ?? "—" },
          { key: "now (UTC)", value: st.now ?? "—", mono: true },
          {
            key: "NTP",
            value: st.ntpOk
              ? label("synchronized")
              : st.ntpActive
                ? label("active, not synchronized")
                : label("off"),
          },
          {
            key: "servers",
            value: (st.servers ?? []).join(", ") || "—",
            mono: true,
          },
        ]}
      />
      {st.reason && (
        <div className="v1-banner" data-state="warn" role="status">
          {st.reason}
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>
        {label("Apply time configuration")}
      </h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 260 }}
          placeholder={label("Timezone (e.g. Europe/Berlin)")}
          aria-label={label("Timezone")}
          value={form.timezone}
          onChange={(e) => setForm({ ...form, timezone: e.target.value })}
        />
        <label style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
          <input
            type="checkbox"
            checked={form.ntp}
            aria-label={label("NTP enabled")}
            onChange={(e) => setForm({ ...form, ntp: e.target.checked })}
          />
          NTP
        </label>
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 420 }}
          placeholder={label("NTP servers (space or comma separated, max 5)")}
          aria-label={label("NTP servers")}
          value={form.servers}
          onChange={(e) => setForm({ ...form, servers: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="time-apply"
          disabled={busy || !formValid}
          onClick={() => void apply()}
        >
          {busy ? label("Applying…") : label("Apply configuration")}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        {label(
          "Time changes persist across restarts. Check the time zone and NTP server names before applying.",
        )}
      </p>
    </PageFrame>
  );
}
