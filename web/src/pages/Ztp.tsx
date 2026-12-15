/**
 * DuckOS V1 — Provisioning and ZTP (P074) page.
 *
 * Issues zero-touch provisioning tokens through the canonical
 * /api/v1/ztp/issue and displays the issued token claims (subject,
 * node, expiry, MAC). The MAC is the operator-secret-keyed digest —
 * the page never shows or stores a secret; redemption is the
 * device-side node-credential boundary and is not exposed here.
 */
import { useState } from "react";
import { APIClient } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface IssuedToken {
  subject?: string;
  scope?: string;
  node?: string;
  issuedAt?: string;
  expiresAt?: string;
  mac?: string;
}

export function ZtpPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [node, setNode] = useState("");
  const [busy, setBusy] = useState(false);
  const [token, setToken] = useState<IssuedToken | null>(null);
  const [note, setNote] = useState<{
    tone: "ok" | "bad";
    text: string;
  } | null>(null);

  const nodeValid = /^[a-z0-9]([a-z0-9._-]{2,63})$/.test(node.trim());

  const issue = async () => {
    setBusy(true);
    setNote(null);
    const res = await client.ztpIssue(
      JSON.stringify({ subject: node.trim(), node: node.trim() }),
    );
    setBusy(false);
    if (res.ok) {
      setToken((res.data ?? {}) as IssuedToken);
      setNote({ tone: "ok", text: "Provisioning token issued." });
    } else {
      setNote({ tone: "bad", text: `Issuance refused: ${res.message}` });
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
      <RuntimeEvidencePanel
        title="Zero-touch provisioning"
        rows={[
          { key: "subject", value: token?.subject ?? "—", mono: true },
          { key: "node", value: token?.node ?? "—", mono: true },
          { key: "issued", value: token?.issuedAt ?? "—" },
          { key: "expires", value: token?.expiresAt ?? "—" },
        ]}
      />
      <h3 style={{ margin: "18px 0 8px" }}>Issue a provisioning token</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 280 }}
          placeholder="Node id (e.g. office-gw-1)"
          aria-label="Node id"
          value={node}
          onChange={(e) => setNode(e.target.value)}
        />
        <button
          type="button"
          className="button button-primary"
          data-testid="ztp-issue"
          disabled={busy || !nodeValid}
          onClick={() => void issue()}
        >
          {busy ? "Issuing…" : "Issue token"}
        </button>
      </div>
      {token?.mac && (
        <p className="v1-mono v1-fs-xs" data-testid="ztp-mac">
          token MAC: {token.mac}
        </p>
      )}
      <p className="v1-subtle v1-fs-xs">
        Issuance mints an HMAC-bound bootstrap credential over the ordered
        claims, keyed on the production secret. The secret itself never appears
        here or in the issued token; redemption is the device-side
        node-credential boundary and is not exposed through this page.
      </p>
    </PageFrame>
  );
}
