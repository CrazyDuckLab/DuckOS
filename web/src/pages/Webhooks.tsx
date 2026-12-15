/**
 * DuckOS V1 — Webhooks (P080) page.
 *
 * Manages the signed-webhook registry through the agent: list, add
 * (https URL + vault credential reference), explicit-confirm removal.
 * The registry honestly reports that outbound delivery is not yet
 * implemented — the page states it instead of implying deliveries
 * fire.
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
  maxRetries?: number;
  backoffSec?: number;
}

export function WebhooksPage({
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
    tone: "ok" | "bad";
    text: string;
  } | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);
  const [form, setForm] = useState({
    id: "",
    url: "",
    secretRef: "",
    events: "",
  });

  const load = (signal?: AbortSignal) =>
    client.fetchWebhooks({ signal }).then(setResult);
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
    webhooks?: Webhook[];
    deliveryImplemented?: boolean;
  };
  const webhooks = data.webhooks ?? [];

  const idOk = /^[a-z0-9]([a-z0-9._-]{0,63})$/.test(form.id.trim());
  const urlOk =
    form.url.trim().startsWith("https://") && form.url.trim().length > 8;
  const refOk = form.secretRef.trim().length > 0;

  const add = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.putWebhook({
      id: form.id.trim(),
      url: form.url.trim(),
      secretRef: form.secretRef.trim(),
      events: form.events
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean),
    });
    setBusy(false);
    if (res.ok) {
      setNote({ tone: "ok", text: "Webhook saved to the registry." });
      setForm({ id: "", url: "", secretRef: "", events: "" });
    } else {
      setNote({ tone: "bad", text: `Refused: ${res.message}` });
    }
    await load();
  };

  const remove = async (id: string) => {
    setBusy(true);
    setNote(null);
    const res = await client.deleteWebhook(id);
    setBusy(false);
    setConfirmDelete(null);
    if (res.ok) {
      setNote({ tone: "ok", text: `Webhook ${id} removed.` });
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
          data-state={note.tone === "ok" ? "good" : "bad"}
          role="status"
        >
          {note.text}
        </div>
      )}
      {!data.deliveryImplemented && (
        <div className="v1-banner" data-state="warn" role="alert">
          Outbound delivery is not implemented yet: the registry persists
          endpoints, but no deliveries fire. This page states that honestly
          rather than implying a delivery log.
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[{ key: "webhooks", value: webhooks.length }]}
      />
      {webhooks.length === 0 ? (
        <p className="v1-mute">The registry is empty.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Id</th>
                <th>URL</th>
                <th>Events</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {webhooks.map((w) => (
                <tr key={w.id}>
                  <td className="v1-mono">{w.id}</td>
                  <td className="v1-mono v1-fs-xs">{w.url}</td>
                  <td>{(w.events ?? []).join(", ") || "—"}</td>
                  <td>
                    {confirmDelete === w.id ? (
                      <>
                        <button
                          type="button"
                          className="button button-primary"
                          data-testid={`wh-delete-confirm-${w.id}`}
                          disabled={busy}
                          onClick={() => w.id && void remove(w.id)}
                        >
                          Confirm remove
                        </button>
                        <button
                          type="button"
                          className="button"
                          disabled={busy}
                          onClick={() => setConfirmDelete(null)}
                        >
                          Cancel
                        </button>
                      </>
                    ) : (
                      <button
                        type="button"
                        className="button"
                        data-testid={`wh-delete-${w.id}`}
                        disabled={busy}
                        onClick={() => setConfirmDelete(w.id ?? null)}
                      >
                        Remove
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Add webhook</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 200 }}
          placeholder="id"
          aria-label="Webhook id"
          value={form.id}
          onChange={(e) => setForm({ ...form, id: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 340 }}
          placeholder="https://endpoint..."
          aria-label="Webhook URL"
          value={form.url}
          onChange={(e) => setForm({ ...form, url: e.target.value })}
        />
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 340 }}
          placeholder='Vault reference JSON ({"id":...,"purpose":"webhook"})'
          aria-label="Webhook secret reference"
          value={form.secretRef}
          onChange={(e) => setForm({ ...form, secretRef: e.target.value })}
        />
        <input
          className="v1-input"
          style={{ maxWidth: 240 }}
          placeholder="Events (comma separated, optional)"
          aria-label="Webhook events"
          value={form.events}
          onChange={(e) => setForm({ ...form, events: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="wh-add"
          disabled={busy || !idOk || !urlOk || !refOk}
          onClick={() => void add()}
        >
          {busy ? "Saving…" : "Save webhook"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Only https endpoints are admitted; the signing secret stays in the vault
        — this page stores the reference. Delivery requires an implemented
        sender and will land behind the same registry.
      </p>
    </PageFrame>
  );
}
