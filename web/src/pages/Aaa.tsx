/**
 * DuckOS V1 — AAA / RADIUS / 802.1X (P062) page.
 *
 * Manages the RADIUS server configuration through the agent: the
 * canonical radiusd.Server (listeners, NAS clients with vault-backed
 * secrets, realms) validated by the package and persisted as a 0600
 * journal. Honest scope: this surface owns configuration and the
 * rendered FreeRADIUS config; a live daemon supervisor is not part
 * of this build and the page says so.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Client {
  name?: string;
  address?: string;
  secret?: string;
  nasType?: string;
}
interface Realm {
  name?: string;
  auth?: string;
  strip?: boolean;
}
interface RadiusServer {
  name?: string;
  listenAuth?: string;
  listenAcct?: string;
  clients?: Client[];
  realms?: Realm[];
}

export function AaaPage({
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
  const [form, setForm] = useState({
    name: "radius-main",
    clientName: "",
    clientAddr: "",
    clientSecretRef: "",
  });

  const load = (signal?: AbortSignal) =>
    client.fetchRadius({ signal }).then(setResult);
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

  const st = (result.data ?? {}) as {
    configured?: boolean;
    server?: RadiusServer;
    renderedOk?: boolean;
    renderReason?: string;
    daemonRunning?: boolean;
    daemonReason?: string;
  };
  const srv = st.server ?? {};

  const formValid =
    /^[a-z][a-z0-9._-]{0,31}$/.test(form.name.trim()) &&
    form.clientName.trim().length > 0 &&
    form.clientAddr.trim().length > 0 &&
    form.clientSecretRef.trim().length > 0;

  const addClient = async () => {
    setBusy(true);
    setNote(null);
    const next: RadiusServer = {
      name: form.name.trim(),
      listenAuth: srv.listenAuth ?? "1812",
      listenAcct: srv.listenAcct ?? "1813",
      clients: [
        ...(srv.clients ?? []),
        {
          name: form.clientName.trim(),
          address: form.clientAddr.trim(),
          secret: form.clientSecretRef.trim(),
        },
      ],
      realms: srv.realms ?? [],
    };
    const res = await client.putRadius(
      next as unknown as Record<string, unknown>,
    );
    setBusy(false);
    if (res.ok) {
      setNote({ tone: "ok", text: "NAS client added to the RADIUS config." });
      setForm({ ...form, clientName: "", clientAddr: "", clientSecretRef: "" });
    } else {
      setNote({ tone: "bad", text: `Refused: ${res.message}` });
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
      {!st.configured ? (
        <p className="v1-mute">
          No RADIUS server is configured. Add the first NAS client below.
        </p>
      ) : (
        <>
          <RuntimeEvidencePanel
            title={`RADIUS server: ${srv.name ?? "—"}`}
            rows={[
              { key: "auth port", value: srv.listenAuth ?? "1812", mono: true },
              { key: "acct port", value: srv.listenAcct ?? "1813", mono: true },
              { key: "NAS clients", value: (srv.clients ?? []).length },
              {
                key: "rendered config",
                value: st.renderedOk ? "valid" : (st.renderReason ?? "—"),
              },
            ]}
          />
          {!st.renderedOk && st.renderReason && (
            <div className="v1-banner" data-state="bad" role="alert">
              Render refused: {st.renderReason}
            </div>
          )}
          {st.daemonReason && (
            <div className="v1-banner" data-state="warn" role="status">
              {st.daemonReason}
            </div>
          )}
          <div className="v1-tablewrap">
            <table className="v1-table">
              <thead>
                <tr>
                  <th>NAS client</th>
                  <th>Address</th>
                  <th>Secret</th>
                </tr>
              </thead>
              <tbody>
                {(srv.clients ?? []).map((c, i) => (
                  <tr key={c.name ?? i}>
                    <td className="v1-mono">{c.name}</td>
                    <td className="v1-mono">{c.address}</td>
                    <td className="v1-mono v1-fs-xs">{c.secret}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Add NAS client</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 220 }}
          placeholder="Server name"
          aria-label="Radius server name"
          value={form.name}
          onChange={(e) => setForm({ ...form, name: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 200 }}
          placeholder="NAS client name"
          aria-label="NAS client name"
          value={form.clientName}
          onChange={(e) => setForm({ ...form, clientName: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 200 }}
          placeholder="NAS address"
          aria-label="NAS address"
          value={form.clientAddr}
          onChange={(e) => setForm({ ...form, clientAddr: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 380 }}
          placeholder='Vault reference JSON ({"id":...,"purpose":"radius"})'
          aria-label="NAS secret reference"
          value={form.clientSecretRef}
          onChange={(e) =>
            setForm({ ...form, clientSecretRef: e.target.value })
          }
        />
        <button
          type="button"
          className="button button-primary"
          data-testid="radius-add"
          disabled={busy || !formValid}
          onClick={() => void addClient()}
        >
          {busy ? "Saving…" : "Save config"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        The NAS shared secret stays in the vault — this page stores the
        reference; the renderer resolves it through the agent at config
        generation. Honest scope: configuration + FreeRADIUS rendering; a live
        daemon supervisor is not part of this build.
      </p>
    </PageFrame>
  );
}
