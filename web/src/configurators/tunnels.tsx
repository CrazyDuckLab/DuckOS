/**
 * DuckOS V1 — Tunnels area configurators (P047–P052).
 *
 * WireGuard, Xray, NetBird: the public API is the typed
 * /api/v1/wireguard and /api/v1/xray surface (proxied to the
 * Agent). The dashboard renders the typed ServerView / PeerView
 * shapes. Private keys and preshared keys are NEVER round-tripped
 * through the dashboard — they live only in the VaultExport
 * contract.
 */
import { useCallback, useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import type {
  WireguardServerView,
  WireguardPeerView,
  XrayServerView,
} from "../api/types";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable, FilterBar } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { UnsupportedFeature } from "../components/UnsupportedFeature";
import {
  wireguardServerToInspector,
  wireguardPeerToInspector,
  xrayServerToInspector,
} from "../components/inspector/selectors";
import { usePrefs } from "../state/store";

export function WireguardServersPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<
    WireguardServerView[]
  > | null>(null);
  const { state, dispatch } = usePrefs();
  const selectedKey =
    state.inspectorObject && state.inspectorObject.pageId === page.id
      ? state.inspectorObject.ref
      : null;
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchWireguardServers({ signal: ctl.signal }).then(setResult);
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
  const servers = result.data;
  const totalPeers = servers.reduce((acc, s) => acc + s.peerCount, 0);
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "servers", value: servers.length },
          { key: "total peers", value: totalPeers },
          {
            key: "with private key",
            value: servers.filter((s) => s.hasPrivateKey).length,
          },
        ]}
      />
      <DataTable<WireguardServerView>
        rows={servers}
        rowKey={(s) => s.ref.id}
        pageSize={20}
        emptyState="No WireGuard servers observed."
        selectedRowKey={selectedKey}
        onRowClick={(row) => {
          dispatch({
            type: "selectObject",
            object: wireguardServerToInspector(page.id, row),
          });
        }}
        columns={[
          {
            key: "name",
            label: "Server",
            render: (s) => <strong>{s.displayName}</strong>,
          },
          {
            key: "iface",
            label: "Interface",
            mono: true,
            render: (s) => s.interface,
          },
          {
            key: "port",
            label: "Listen port",
            mono: true,
            numeric: true,
            render: (s) => s.listenPort,
          },
          {
            key: "addresses",
            label: "Addresses",
            mono: true,
            render: (s) => s.addresses.join(", ") || "—",
          },
          {
            key: "peerCount",
            label: "Peers",
            mono: true,
            numeric: true,
            render: (s) => s.peerCount,
          },
          {
            key: "publicKeyDigest",
            label: "Public key digest",
            mono: true,
            render: (s) => s.publicKeyDigest.slice(0, 16) + "…",
          },
          {
            key: "hasPrivateKey",
            label: "Private key",
            render: (s) => (
              <span
                className="v1-pill"
                data-state={s.hasPrivateKey ? "good" : "warn"}
              >
                {s.hasPrivateKey ? "present (VaultExport)" : "absent"}
              </span>
            ),
          },
        ]}
      />
      <p className="v1-subtle v1-fs-xs">
        Public keys are shown as a sha256 digest only — never the raw bytes.
        Private keys are reachable via the dedicated VaultExport contract
        (one-time export, never stored).
      </p>
    </PageFrame>
  );
}

export function WireguardPeersPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<WireguardPeerView[]> | null>(
    null,
  );
  const [servers, setServers] = useState<FetchResult<
    WireguardServerView[]
  > | null>(null);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState("");
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const [creating, setCreating] = useState(false);
  const [form, setForm] = useState({
    serverId: "",
    displayName: "",
    publicKey: "",
    allowedIPs: "10.66.66.2/32",
    endpoint: "",
    persistentKeepalive: 25,
    intent: "full-tunnel",
    enabled: true,
  });
  const { state, dispatch } = usePrefs();
  const selectedKey =
    state.inspectorObject && state.inspectorObject.pageId === page.id
      ? state.inspectorObject.ref
      : null;

  const load = useCallback(
    async (ctl: AbortController) => {
      // Server-scoped listing: the WG catalog pins peers to a server,
      // so a global peer list does not exist.
      const srv = await client.fetchWireguardServers({ signal: ctl.signal });
      setServers(srv);
      if (!srv.ok) {
        setResult({
          ok: false,
          reason: srv.reason,
          message: srv.message,
          status: srv.status,
        });
        return;
      }
      const serverList = srv.data as WireguardServerView[];
      const all: WireguardPeerView[] = [];
      let failure: string | null = null;
      for (const server of serverList) {
        const pr = await client.fetch(
          `${APIClient.ENDPOINTS.wireguardPeers}?server=${encodeURIComponent(server.ref.id)}`,
          null,
          { signal: ctl.signal },
        );
        if (pr.ok && Array.isArray(pr.data)) {
          all.push(...(pr.data as WireguardPeerView[]));
        } else if (!pr.ok && pr.reason !== "missing") {
          failure = pr.message ?? "peer listing failed";
        }
      }
      if (failure && all.length === 0) {
        setResult({
          ok: false,
          reason: "failed",
          message: failure,
          status: 503,
        });
        return;
      }
      setResult({ ok: true, age: 0, data: all });
    },
    [client],
  );

  useEffect(() => {
    const ctl = new AbortController();
    void load(ctl);
    return () => ctl.abort();
  }, [load]);

  const publicKeyValid = (k: string) =>
    /^[A-Za-z0-9+/]{42}[A-Za-z0-9+/=]$/.test(k.trim());

  const formValid =
    form.serverId.length > 0 &&
    /^[a-z0-9][a-z0-9._-]{0,47}$/.test(form.displayName) &&
    publicKeyValid(form.publicKey) &&
    form.allowedIPs
      .split(",")
      .every((p) => /^(\d{1,3}\.\d{1,3}){3}\/\d{1,2}$/.test(p.trim()));

  if (!result || !servers)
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

  const peers = result.data;
  const serverList = (servers.ok ? servers.data : []) as WireguardServerView[];
  const filtered = peers.filter((p) => {
    if (!query) return true;
    return `${p.displayName} ${p.publicKeyDigest}`
      .toLowerCase()
      .includes(query.toLowerCase());
  });

  const createPeer = async () => {
    setBusy("create");
    setNote(null);
    const payload = {
      id: crypto.randomUUID().replace(/-/g, ""),
      serverId: form.serverId,
      name: form.displayName,
      publicKey: form.publicKey.trim(),
      allowedIPs: form.allowedIPs
        .split(",")
        .map((p) => p.trim())
        .filter(Boolean),
      endpoint: form.endpoint.trim(),
      persistentKeepalive: form.persistentKeepalive,
      intent: form.intent,
      enabled: form.enabled,
    };
    const res = await client.wireguardCreatePeer(payload);
    setBusy("");
    if (res.ok) {
      setCreating(false);
      setNote({
        tone: "ok",
        text: "Peer created and applied to the runtime.",
      });
    } else {
      const body = ((res as { data?: unknown }).data ?? {}) as {
        message?: string;
      };
      setNote({
        tone: "bad",
        text: `Create refused: ${body.message ?? res.message ?? "see the router logs"}`,
      });
    }
    await load(new AbortController());
  };

  const deletePeer = async (peer: WireguardPeerView) => {
    setBusy(peer.ref.id);
    setNote(null);
    const res = await client.wireguardDeletePeer(peer.ref.id);
    setBusy("");
    if (res.ok) {
      setNote({
        tone: "ok",
        text: "Peer removed from the catalog and the runtime.",
      });
    } else {
      const body = ((res as { data?: unknown }).data ?? {}) as {
        message?: string;
      };
      setNote({
        tone: "bad",
        text: `Delete refused: ${body.message ?? "see the router logs"}`,
      });
    }
    await load(new AbortController());
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      {note && (
        <div className="v1-banner" data-kind={note.tone} role="status">
          {note.text}
        </div>
      )}
      {serverList.length === 0 && (
        <div className="v1-banner" data-kind="warn" role="status">
          Create a WireGuard server first — peers attach to a server.
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[
          { key: "peers", value: peers.length },
          { key: "enabled", value: peers.filter((p) => p.enabled).length },
          {
            key: "with preshared key",
            value: peers.filter((p) => p.hasPresharedKey).length,
          },
        ]}
      />
      {creating && (
        <div className="v1-card">
          <div className="card-head">
            <h3>New WireGuard peer</h3>
          </div>
          <div className="v1-form-grid">
            <label>
              Server
              <select
                value={form.serverId}
                onChange={(e) => setForm({ ...form, serverId: e.target.value })}
              >
                <option value="">— select server —</option>
                {serverList.map((srv) => (
                  <option key={srv.ref.id} value={srv.ref.id}>
                    {srv.displayName} ({srv.ref.id})
                  </option>
                ))}
              </select>
            </label>
            <label>
              Peer name
              <input
                type="text"
                value={form.displayName}
                onChange={(e) =>
                  setForm({ ...form, displayName: e.target.value })
                }
                placeholder="roadwarrior-alice"
              />
            </label>
            <label>
              Public key (base64, 32 bytes)
              <input
                type="text"
                value={form.publicKey}
                onChange={(e) =>
                  setForm({ ...form, publicKey: e.target.value })
                }
              />
            </label>
            <label>
              Allowed IPs (comma-separated CIDRs)
              <input
                type="text"
                value={form.allowedIPs}
                onChange={(e) =>
                  setForm({ ...form, allowedIPs: e.target.value })
                }
              />
            </label>
            <label>
              Endpoint (optional)
              <input
                type="text"
                value={form.endpoint}
                onChange={(e) => setForm({ ...form, endpoint: e.target.value })}
                placeholder="203.0.113.9:51820"
              />
            </label>
            <label>
              Persistent keepalive (seconds)
              <input
                type="number"
                min={0}
                max={120}
                value={form.persistentKeepalive}
                onChange={(e) =>
                  setForm({
                    ...form,
                    persistentKeepalive: Number(e.target.value) || 0,
                  })
                }
              />
            </label>
            <label>
              Isolation intent
              <select
                value={form.intent}
                onChange={(e) => setForm({ ...form, intent: e.target.value })}
              >
                <option value="full-tunnel">full-tunnel</option>
                <option value="router-only">router-only</option>
                <option value="internet-only">internet-only</option>
                <option value="selection">selection</option>
                <option value="custom">custom</option>
              </select>
            </label>
          </div>
          <div className="v4-row" style={{ marginTop: 8 }}>
            <button
              type="button"
              className="button button-primary"
              disabled={busy !== "" || !formValid}
              onClick={createPeer}
            >
              {busy === "create" ? "Creating…" : "Create peer"}
            </button>
            <button
              type="button"
              className="button"
              disabled={busy !== ""}
              onClick={() => setCreating(false)}
            >
              Cancel
            </button>
          </div>
        </div>
      )}
      <FilterBar
        value={query}
        onChange={setQuery}
        placeholder="Filter peers by name or key digest"
        right={
          <span className="v1-subtle v1-fs-xs">
            {filtered.length} of {peers.length}
          </span>
        }
      />
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <button
          type="button"
          className="button button-primary"
          disabled={busy !== "" || serverList.length === 0}
          onClick={() => setCreating(true)}
        >
          Add peer
        </button>
      </div>
      <DataTable<WireguardPeerView>
        rows={filtered}
        rowKey={(p) => p.ref.id}
        pageSize={25}
        emptyState="No peers match this view."
        selectedRowKey={selectedKey}
        onRowClick={(row) => {
          dispatch({
            type: "selectObject",
            object: wireguardPeerToInspector(page.id, row),
          });
        }}
        columns={[
          {
            key: "name",
            label: "Peer",
            render: (p) => <strong>{p.displayName}</strong>,
          },
          {
            key: "allowedIPs",
            label: "Allowed IPs",
            render: (p) => (
              <span className="v1-mono">{p.allowedIPs.join(", ") || "—"}</span>
            ),
          },
          {
            key: "actions",
            label: "",
            render: (p) => (
              <button
                type="button"
                className="button"
                disabled={busy !== "" || !p.enabled}
                onClick={() => deletePeer(p)}
              >
                {busy === p.ref.id ? "Removing…" : "Remove"}
              </button>
            ),
          },
        ]}
      />
    </PageFrame>
  );
}
export function XrayServersPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<XrayServerView[]> | null>(
    null,
  );
  const { state, dispatch } = usePrefs();
  const selectedKey =
    state.inspectorObject && state.inspectorObject.pageId === page.id
      ? state.inspectorObject.ref
      : null;
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchXrayServers({ signal: ctl.signal }).then(setResult);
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
      <RuntimeEvidencePanel
        rows={[
          { key: "servers", value: result.data.length },
          {
            key: "total users",
            value: result.data.reduce((acc, s) => acc + s.userCount, 0),
          },
        ]}
      />
      <DataTable<XrayServerView>
        rows={result.data}
        rowKey={(s) => s.ref.id}
        pageSize={20}
        emptyState="No Xray servers observed."
        selectedRowKey={selectedKey}
        onRowClick={(row) => {
          dispatch({
            type: "selectObject",
            object: xrayServerToInspector(page.id, row),
          });
        }}
        columns={[
          {
            key: "name",
            label: "Server",
            render: (s) => <strong>{s.displayName}</strong>,
          },
          { key: "protocol", label: "Protocol" },
          { key: "listen", label: "Listen", mono: true },
          { key: "port", label: "Port", mono: true, numeric: true },
          { key: "userCount", label: "Users", mono: true, numeric: true },
        ]}
      />
    </PageFrame>
  );
}

export const TunnelSubareaSpecs: Record<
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
  P050: {
    endpoint: "/api/v1/xray/users",
    columns: [
      { key: "user", label: "User" },
      { key: "quota", label: "Quota" },
      { key: "used", label: "Used" },
    ],
  },
  P052: {
    endpoint: "/api/v1/netbird",
    columns: [
      { key: "tunnel", label: "Tunnel" },
      { key: "status", label: "Status" },
      { key: "peer", label: "Peer" },
    ],
  },
};

export function TunnelSubareaStub({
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
      blocker="This tunnels area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}
