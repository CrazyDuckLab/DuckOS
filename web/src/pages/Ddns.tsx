/**
 * DuckOS V1 — DDNS (P021) page.
 *
 * Real record management over the agent surface: journal readback,
 * create/update of validated records (hostname, provider, WAN, TTL,
 * CGNAT awareness, vault credential reference — the credential itself
 * never transits this page), on-demand update runs with honest
 * outcomes, explicit-confirm removal.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface DdnsRecord {
  id?: string;
  hostname?: string;
  provider?: string;
  wanId?: string;
  zoneId?: string;
  ttl?: number;
  cgnatAware?: boolean;
}
interface DdnsState {
  recordId?: string;
  currentAddress?: string;
  detectedPublic?: string;
  lastSuccess?: string;
  lastError?: string;
  consecutiveFails?: number;
}

const PROVIDERS = [
  "custom",
  "cloudflare",
  "hetzner",
  "digitalocean",
  "route53",
];
const hostPattern =
  /^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/;

export function DdnsPage({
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
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [form, setForm] = useState({
    hostname: "",
    provider: "custom",
    wanId: "",
    zoneId: "",
    ttl: "300",
    cgnatAware: true,
    vaultRef: "",
  });

  const load = (signal?: AbortSignal) =>
    client.fetchDdns({ signal }).then(setResult);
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

  const data = (result.data ?? {}) as {
    supported?: boolean;
    reason?: string;
    records?: DdnsRecord[];
    states?: DdnsState[];
  };
  const records = data.records ?? [];
  const states = data.states ?? [];
  const stateFor = (id?: string) => states.find((s) => s.recordId === id) ?? {};

  const formValid =
    hostPattern.test(form.hostname) &&
    PROVIDERS.includes(form.provider) &&
    form.wanId.trim().length > 0 &&
    /^\d+$/.test(form.ttl) &&
    Number(form.ttl) >= 60 &&
    Number(form.ttl) <= 86400 &&
    form.vaultRef.trim().length > 0;

  const save = async () => {
    setBusy("save");
    setNote(null);
    const id = crypto.randomUUID().replace(/-/g, "").slice(0, 24);
    const res = await client.putDdnsRecord({
      id,
      hostname: form.hostname.trim(),
      provider: form.provider,
      wanId: form.wanId.trim(),
      zoneId: form.zoneId.trim(),
      ttl: Number(form.ttl),
      cgnatAware: form.cgnatAware,
      vaultRef: form.vaultRef.trim(),
    });
    setBusy("");
    if (res.ok) {
      setNote({ tone: "ok", text: "Record saved to the DDNS journal." });
      setForm({
        hostname: "",
        provider: "custom",
        wanId: "",
        zoneId: "",
        ttl: "300",
        cgnatAware: true,
        vaultRef: "",
      });
    } else {
      setNote({ tone: "bad", text: `Record refused: ${res.message}` });
    }
    await load();
  };

  const updateNow = async (id: string) => {
    setBusy("update-" + id);
    setNote(null);
    const res = await client.runDdnsUpdate(id);
    setBusy("");
    const body = ((res as { data?: unknown }).data ?? {}) as {
      status?: string;
      reason?: string;
    };
    if (res.ok) {
      setNote({ tone: "ok", text: `Update succeeded for ${id}.` });
    } else {
      setNote({
        tone: "bad",
        text: `Update failed: ${body.reason ?? res.message}`,
      });
    }
    await load();
  };

  const remove = async (id: string) => {
    setBusy("delete-" + id);
    const res = await client.deleteDdnsRecord(id);
    setBusy("");
    setConfirmDelete(null);
    if (res.ok) {
      setNote({ tone: "ok", text: `Record ${id} removed.` });
    } else {
      setNote({ tone: "bad", text: `Remove refused: ${res.message}` });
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
      {!data.supported && (
        <div className="v1-banner" data-state="warn" role="status">
          {data.reason || "DDNS is not available."}
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[{ key: "records", value: records.length }]}
      />
      {records.length === 0 ? (
        <p className="v1-mute">No DDNS records in the journal.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Hostname</th>
                <th>Provider</th>
                <th>WAN</th>
                <th>Address</th>
                <th>Last success</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {records.map((r) => {
                const st = stateFor(r.id);
                return (
                  <tr key={r.id}>
                    <td className="v1-mono">{r.hostname}</td>
                    <td>{r.provider}</td>
                    <td className="v1-mono">{r.wanId}</td>
                    <td className="v1-mono">{st.currentAddress ?? "—"}</td>
                    <td>{st.lastSuccess ?? "never"}</td>
                    <td>
                      {(st.consecutiveFails ?? 0) > 0 ? (
                        <span
                          className="v1-pill"
                          data-state="warn"
                          title={st.lastError}
                        >
                          failing ×{st.consecutiveFails}
                        </span>
                      ) : st.lastSuccess ? (
                        <span className="v1-pill" data-state="good">
                          updated
                        </span>
                      ) : (
                        <span className="v1-pill" data-state="muted">
                          pending
                        </span>
                      )}
                    </td>
                    <td>
                      <button
                        type="button"
                        className="button"
                        data-testid={`ddns-update-${r.id}`}
                        disabled={busy !== ""}
                        onClick={() => r.id && void updateNow(r.id)}
                      >
                        {busy === "update-" + r.id ? "Updating…" : "Update now"}
                      </button>
                      {confirmDelete === r.id ? (
                        <>
                          <button
                            type="button"
                            className="button button-primary"
                            data-testid={`ddns-delete-confirm-${r.id}`}
                            disabled={busy !== ""}
                            onClick={() => r.id && void remove(r.id)}
                          >
                            Confirm remove
                          </button>
                          <button
                            type="button"
                            className="button"
                            disabled={busy !== ""}
                            onClick={() => setConfirmDelete(null)}
                          >
                            Cancel
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          className="button"
                          data-testid={`ddns-delete-${r.id}`}
                          disabled={busy !== ""}
                          onClick={() => setConfirmDelete(r.id ?? null)}
                        >
                          Remove
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Add record</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 260 }}
          placeholder="hostname (FQDN)"
          aria-label="Record hostname"
          value={form.hostname}
          onChange={(e) => setForm({ ...form, hostname: e.target.value })}
        />
        <select
          aria-label="Record provider"
          value={form.provider}
          onChange={(e) => setForm({ ...form, provider: e.target.value })}
        >
          {PROVIDERS.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 140 }}
          placeholder="WAN id"
          aria-label="Record WAN id"
          value={form.wanId}
          onChange={(e) => setForm({ ...form, wanId: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 200 }}
          placeholder="Zone id (provider-specific)"
          aria-label="Record zone id"
          value={form.zoneId}
          onChange={(e) => setForm({ ...form, zoneId: e.target.value })}
        />
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input"
          style={{ maxWidth: 120 }}
          placeholder="TTL (60..86400)"
          aria-label="Record TTL"
          value={form.ttl}
          onChange={(e) => setForm({ ...form, ttl: e.target.value })}
        />
        <label style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
          <input
            type="checkbox"
            checked={form.cgnatAware}
            aria-label="Record CGNAT aware"
            onChange={(e) => setForm({ ...form, cgnatAware: e.target.checked })}
          />
          refuse CGNAT addresses
        </label>
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 420 }}
          placeholder='Vault reference JSON ({"id":...,"purpose":"ddns"})'
          aria-label="Record vault reference"
          value={form.vaultRef}
          onChange={(e) => setForm({ ...form, vaultRef: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="ddns-save"
          disabled={busy !== "" || !formValid}
          onClick={() => void save()}
        >
          {busy === "save" ? "Saving…" : "Save record"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Credentials stay in the vault: this page stores only the reference; the
        agent resolves the token at update time and it never appears in argv,
        logs, or this surface. The custom provider speaks dyndns2 and requires
        an endpoint base URL in the zone field.
      </p>
    </PageFrame>
  );
}
