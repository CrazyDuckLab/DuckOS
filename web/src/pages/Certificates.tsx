/**
 * DuckOS V1 — Certificates / ACME (P060) page.
 *
 * Manages ACME renewal registrations through the agent: the renewal
 * registry with domains, provider, state and last-attempts evidence.
 * The payload honestly states transportWired:false — this build's
 * surface is a validated renewal registry; live issuance requires a
 * wired directory transport. ACME issuance recording is also visible
 * through the PKI registry (P061).
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Renewal {
  id?: string;
  domains?: string[];
  provider?: string;
  state?: string;
  lastError?: string;
  attempts?: number;
}

const domainPattern =
  /^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/;

export function CertificatesPage({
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
  const [domains, setDomains] = useState("");
  const [provider, setProvider] = useState("cloudflare");

  const load = (signal?: AbortSignal) =>
    client.fetchAcme({ signal }).then(setResult);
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
    renewals?: Renewal[];
    transportWired?: boolean;
    reason?: string;
  };
  const renewals = data.renewals ?? [];

  const domainList = domains
    .split(/[\s,]+/)
    .map((d) => d.trim())
    .filter(Boolean);
  const domainsOk =
    domainList.length > 0 &&
    domainList.length <= 100 &&
    domainList.every((d) => domainPattern.test(d));

  const add = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.putAcmeRenewal({
      domains: domainList,
      provider,
    });
    setBusy(false);
    if (res.ok) {
      setNote({ tone: "ok", text: "Renewal registered." });
      setDomains("");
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
      {!data.transportWired && (
        <div className="v1-banner" data-state="warn" role="alert">
          {data.reason ||
            "No live ACME directory transport is wired in this build: the surface is a validated renewal registry. Live issuance requires a wired transport."}
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[{ key: "renewals", value: renewals.length }]}
      />

      {renewals.length === 0 ? (
        <p className="v1-mute">No ACME renewals registered.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Id</th>
                <th>Domains</th>
                <th>Provider</th>
                <th>State</th>
                <th>Attempts</th>
              </tr>
            </thead>
            <tbody>
              {renewals.map((r) => (
                <tr key={r.id}>
                  <td className="v1-mono v1-fs-xs">{r.id}</td>
                  <td className="v1-mono">{(r.domains ?? []).join(", ")}</td>
                  <td>{r.provider}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={
                        r.state === "issued"
                          ? "good"
                          : r.state === "failed"
                            ? "bad"
                            : "warn"
                      }
                    >
                      {r.state ?? "—"}
                    </span>
                  </td>
                  <td>{r.attempts ?? 0}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>Register renewal</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 420 }}
          placeholder="Domains (comma separated, e.g. router.example.net)"
          aria-label="ACME domains"
          value={domains}
          onChange={(e) => setDomains(e.target.value)}
        />
        <select
          aria-label="ACME provider"
          value={provider}
          onChange={(e) => setProvider(e.target.value)}
        >
          <option value="cloudflare">cloudflare</option>
          <option value="hetzner">hetzner</option>
          <option value="digitalocean">digitalocean</option>
          <option value="route53">route53</option>
        </select>
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="acme-add"
          disabled={busy || !domainsOk}
          onClick={() => void add()}
        >
          {busy ? "Saving…" : "Register renewal"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        The renewal registry validates the canonical domain shapes and the DNS
        provider; challenge answering (HTTP-01/DNS-01/TLS-ALPN-01) is the web
        server's job and requires a wired directory transport. Issued
        certificates are visible in the PKI registry (P061).
      </p>
    </PageFrame>
  );
}
