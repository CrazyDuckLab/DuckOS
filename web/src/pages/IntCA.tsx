/**
 * DuckOS V1 — Internal PKI / SSH CA (P061) page.
 *
 * Manages the internal PKI registry through the agent: CAs (with
 * vault-backed keys), issued certificates, revocation. The payload
 * honestly states signingImplemented:false and acmeImplemented:false
 * — this surface owns the registry, not live X.509 signing or ACME.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface CA {
  name?: string;
  type?: string;
  certPath?: string;
  keyVaultRef?: string;
  validFrom?: string;
  validUntil?: string;
}
interface IssuedCert {
  serial?: string;
  subject?: string;
  caName?: string;
  notAfter?: string;
  revoked?: boolean;
}

export function IntCAPage({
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
    caName: "",
    caType: "root",
    certPath: "",
    keyVaultRef: "",
  });

  const load = (signal?: AbortSignal) =>
    client.fetchIntCA({ signal }).then(setResult);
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
    cas?: CA[];
    issued?: IssuedCert[];
    signingImplemented?: boolean;
    acmeImplemented?: boolean;
  };
  const cas = data.cas ?? [];
  const issued = data.issued ?? [];

  const caValid =
    /^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,63}$/.test(form.caName.trim()) &&
    (form.caType === "root" || form.caType === "intermediate") &&
    form.certPath.trim().startsWith("/") &&
    form.keyVaultRef.trim().length > 0;

  const addCA = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.putIntCACertificateAuthority({
      name: form.caName.trim(),
      type: form.caType,
      certPath: form.certPath.trim(),
      keyVaultRef: form.keyVaultRef.trim(),
    });
    setBusy(false);
    if (res.ok) {
      setNote({ tone: "ok", text: "CA registered." });
      setForm({ ...form, caName: "", certPath: "", keyVaultRef: "" });
    } else {
      setNote({ tone: "bad", text: `Refused: ${res.message}` });
    }
    await load();
  };

  const revoke = async (serial: string) => {
    setBusy(true);
    setNote(null);
    const res = await client.revokeIntCACertificate(serial);
    setBusy(false);
    if (res.ok) {
      setNote({ tone: "ok", text: `Certificate ${serial} revoked.` });
    } else {
      setNote({ tone: "bad", text: `Revocation refused: ${res.message}` });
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
      {!data.signingImplemented && (
        <div className="v1-banner" data-state="warn" role="alert">
          Registry scope: this surface records CAs, issued certificates and
          revocations. Live X.509 signing is not implemented in this build, and
          external ACME CAs are out of scope — both stated here rather than
          implied.
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[
          { key: "CAs", value: cas.length },
          { key: "issued", value: issued.length },
          { key: "revoked", value: issued.filter((c) => c.revoked).length },
        ]}
      />

      <h3 style={{ margin: "18px 0 8px" }}>Certificate authorities</h3>
      {cas.length === 0 ? (
        <p className="v1-mute">No CAs registered.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Name</th>
                <th>Type</th>
                <th>Cert path</th>
                <th>Key</th>
                <th>Valid until</th>
              </tr>
            </thead>
            <tbody>
              {cas.map((c) => (
                <tr key={c.name}>
                  <td className="v1-mono">{c.name}</td>
                  <td>{c.type}</td>
                  <td className="v1-mono v1-fs-xs">{c.certPath}</td>
                  <td className="v1-mono v1-fs-xs">{c.keyVaultRef}</td>
                  <td>{c.validUntil ?? "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Issued certificates</h3>
      {issued.length === 0 ? (
        <p className="v1-mute">No issued certificates recorded.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Serial</th>
                <th>Subject</th>
                <th>CA</th>
                <th>Not after</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {issued.map((c) => (
                <tr key={c.serial}>
                  <td className="v1-mono v1-fs-xs">{c.serial}</td>
                  <td>{c.subject}</td>
                  <td className="v1-mono">{c.caName}</td>
                  <td>{c.notAfter ?? "—"}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={c.revoked ? "bad" : "good"}
                    >
                      {c.revoked ? "revoked" : "active"}
                    </span>
                  </td>
                  <td>
                    {!c.revoked && (
                      <button
                        type="button"
                        className="button"
                        data-testid={`intca-revoke-${c.serial}`}
                        disabled={busy}
                        onClick={() => c.serial && void revoke(c.serial)}
                      >
                        Revoke
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Register CA</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 200 }}
          placeholder="CA name"
          aria-label="CA name"
          value={form.caName}
          onChange={(e) => setForm({ ...form, caName: e.target.value })}
        />
        <select
          aria-label="CA type"
          value={form.caType}
          onChange={(e) => setForm({ ...form, caType: e.target.value })}
        >
          <option value="root">root</option>
          <option value="intermediate">intermediate</option>
        </select>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 280 }}
          placeholder="Certificate path (/...)"
          aria-label="CA certificate path"
          value={form.certPath}
          onChange={(e) => setForm({ ...form, certPath: e.target.value })}
        />
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 300 }}
          placeholder="Vault key reference JSON"
          aria-label="CA key vault reference"
          value={form.keyVaultRef}
          onChange={(e) => setForm({ ...form, keyVaultRef: e.target.value })}
        />
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="intca-add-ca"
          disabled={busy || !caValid}
          onClick={() => void addCA()}
        >
          {busy ? "Saving…" : "Register CA"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        The private key stays in the vault by reference. Only https-bound
        registry records are stored; revocation marks the certificate in the
        journal and is visible to every consumer of the registry.
      </p>
    </PageFrame>
  );
}
