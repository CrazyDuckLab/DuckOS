/**
 * DuckOS V1 — Services area configurators (P051, P058–P066).
 *
 * Live:
 *  - P058 Services / Listeners via /overview.services
 *  - P073 (handled by router — sites) via /sites
 *  - P025 (Wi-Fi) via /wifi
 *
 * Stubs:
 *  - P051 Subscriptions, P059 Sites (extended), P060 Certificates,
 *    P061 PKI, P062 AAA, P063 Time, P064 Telemetry, P065 UPnP, P066 Portal
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable, FilterBar } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { UnsupportedFeature } from "../components/UnsupportedFeature";
import { serviceToInspector } from "../components/inspector/selectors";
import { usePrefs } from "../state/store";
import type { Overview } from "../../../shared/api/types";

export function ServicesLivePage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<Overview> | null>(null);
  const [filter, setFilter] = useState<"all" | "active" | "failed">("all");
  const [query, setQuery] = useState("");
  const { state, dispatch } = usePrefs();
  const selectedKey =
    state.inspectorObject && state.inspectorObject.pageId === page.id
      ? state.inspectorObject.ref
      : null;
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchOverview({ signal: ctl.signal }).then(setResult);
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

  const q = query.toLowerCase();
  const filtered = result.data.services.filter((s) => {
    if (filter === "active" && s.activeState !== "active") return false;
    if (
      filter === "failed" &&
      s.activeState !== "failed" &&
      s.subState !== "failed"
    )
      return false;
    if (!q) return true;
    return `${s.name} ${s.loadState} ${s.activeState} ${s.subState}`
      .toLowerCase()
      .includes(q);
  });

  const counts = {
    total: result.data.services.length,
    active: result.data.services.filter((s) => s.activeState === "active")
      .length,
    failed: result.data.services.filter(
      (s) => s.activeState === "failed" || s.subState === "failed",
    ).length,
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "total", value: counts.total },
          { key: "active", value: counts.active },
          { key: "failed", value: counts.failed },
        ]}
        observedAt={result.data.observedAt}
      />
      <FilterBar
        value={query}
        onChange={setQuery}
        placeholder="Filter services"
        right={
          <select
            className="v1-select"
            value={filter}
            onChange={(e) => setFilter(e.target.value as typeof filter)}
            aria-label="State filter"
          >
            <option value="all">All</option>
            <option value="active">Active</option>
            <option value="failed">Failed</option>
          </select>
        }
      />
      <DataTable
        rows={filtered}
        rowKey={(s) => `${s.name}`}
        pageSize={25}
        initialSort={{ key: "name", direction: "asc" }}
        emptyState="No services match this view."
        selectedRowKey={selectedKey}
        onRowClick={(row) => {
          dispatch({
            type: "selectObject",
            object: serviceToInspector(page.id, {
              name: row.name,
              kind: "systemd",
              listen: "—",
              port: 0,
              protocol: "—",
              state: row.activeState,
            }),
          });
        }}
        columns={[
          {
            key: "name",
            label: "Service",
            mono: true,
            render: (s) => <strong>{s.name}</strong>,
          },
          {
            key: "loadState",
            label: "Load",
            render: (s) => (
              <span
                className="v1-pill"
                data-state={s.loadState === "loaded" ? "good" : "warn"}
              >
                {s.loadState}
              </span>
            ),
          },
          {
            key: "activeState",
            label: "Active",
            render: (s) => (
              <span
                className="v1-pill"
                data-state={
                  s.activeState === "active"
                    ? "good"
                    : s.activeState === "failed"
                      ? "bad"
                      : "warn"
                }
              >
                {s.activeState}
              </span>
            ),
          },
          { key: "subState", label: "Sub", render: (s) => s.subState },
        ]}
      />
    </PageFrame>
  );
}

export function SubscriptionsPage({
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
  const [form, setForm] = useState({
    name: "",
    profileIds: "",
    enabled: true,
    expiresAt: "",
  });
  const [confirmDelete, setConfirmDelete] = useState<string | null>(null);

  const load = (signal?: AbortSignal) =>
    client.fetchXraySubscriptions({ signal }).then(setResult);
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

  const subs = (Array.isArray(result.data) ? result.data : []) as Array<{
    id?: string;
    name?: string;
    profileIds?: string[];
    enabled?: boolean;
    expiresAt?: string;
  }>;

  // The xray catalog enforces the canonical shapes: subscription ids
  // are 32 hex chars (generated here), names are lowercase slugs, and
  // every profile reference is a 32-hex catalog id.
  const idPattern = /^[0-9a-f]{32}$/;
  const namePattern = /^[a-z][a-z0-9._-]{0,47}$/;
  const profileOk = (raw: string) =>
    raw
      .split(",")
      .map((p) => p.trim())
      .filter((p) => p.length > 0)
      .every((p) => idPattern.test(p));

  const create = async () => {
    setBusy("create");
    setNote(null);
    const profileIds = form.profileIds
      .split(",")
      .map((p) => p.trim())
      .filter((p) => p.length > 0);
    const payload: Record<string, unknown> = {
      id: crypto.randomUUID().replace(/-/g, ""),
      name: form.name.trim(),
      profileIds,
      enabled: form.enabled,
    };
    if (form.expiresAt.trim()) payload.expiresAt = form.expiresAt.trim();
    const res = await client.createXraySubscription(payload);
    setBusy("");
    if (res.ok) {
      setForm({ name: "", profileIds: "", enabled: true, expiresAt: "" });
      setNote({ tone: "ok", text: "Subscription saved to the xray catalog." });
    } else {
      setNote({ tone: "bad", text: `Subscription refused: ${res.message}` });
    }
    await load();
  };

  const remove = async (id: string) => {
    setBusy("delete");
    setNote(null);
    const res = await client.deleteXraySubscription(id);
    setBusy("");
    setConfirmDelete(null);
    if (res.ok) {
      setNote({ tone: "ok", text: `Subscription ${id} removed.` });
    } else {
      setNote({ tone: "bad", text: `Remove refused: ${res.message}` });
    }
    await load();
  };

  const formValid =
    namePattern.test(form.name.trim()) &&
    profileOk(form.profileIds) &&
    form.profileIds.trim().length > 0 &&
    (form.expiresAt.trim() === "" ||
      !Number.isNaN(Date.parse(form.expiresAt.trim())));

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
        rows={[{ key: "subscriptions", value: subs.length }]}
      />
      {subs.length === 0 ? (
        <p className="v1-mute">No subscriptions in the xray catalog yet.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Subscription</th>
                <th>Profiles</th>
                <th>State</th>
                <th>Expires</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {subs.map((s, i) => (
                <tr key={s.id ?? i}>
                  <td>
                    <strong>{s.name ?? "—"}</strong>
                    <div className="v1-mono v1-fs-xs">{s.id ?? ""}</div>
                  </td>
                  <td className="v1-mono">{(s.profileIds ?? []).join(", ")}</td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={s.enabled ? "good" : "warn"}
                    >
                      {s.enabled ? "enabled" : "disabled"}
                    </span>
                  </td>
                  <td>{s.expiresAt ?? "—"}</td>
                  <td>
                    {confirmDelete === s.id ? (
                      <>
                        <button
                          type="button"
                          className="button button-primary"
                          data-testid={`sub-delete-confirm-${s.id}`}
                          disabled={busy !== ""}
                          onClick={() => s.id && void remove(s.id)}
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
                        data-testid={`sub-delete-${s.id}`}
                        disabled={busy !== ""}
                        onClick={() => setConfirmDelete(s.id ?? null)}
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

      <h3 style={{ margin: "18px 0 8px" }}>Add subscription</h3>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input"
          style={{ maxWidth: 240 }}
          placeholder="Name (lowercase slug, e.g. family-plan)"
          aria-label="Subscription name"
          value={form.name}
          onChange={(e) => setForm({ ...form, name: e.target.value })}
        />
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input v1-mono"
          style={{ maxWidth: 420 }}
          placeholder="Profile ids, comma-separated (must exist in the catalog)"
          aria-label="Subscription profile ids"
          value={form.profileIds}
          onChange={(e) => setForm({ ...form, profileIds: e.target.value })}
        />
      </div>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <input
          className="v1-input"
          style={{ maxWidth: 240 }}
          placeholder="Expires at (RFC3339, optional)"
          aria-label="Subscription expires at"
          value={form.expiresAt}
          onChange={(e) => setForm({ ...form, expiresAt: e.target.value })}
        />
        <label style={{ display: "inline-flex", gap: 6, alignItems: "center" }}>
          <input
            type="checkbox"
            checked={form.enabled}
            aria-label="Subscription enabled"
            onChange={(e) => setForm({ ...form, enabled: e.target.checked })}
          />
        </label>
      </div>
      <div className="v4-row">
        <button
          type="button"
          className="button button-primary"
          data-testid="sub-create"
          disabled={busy !== "" || !formValid}
          onClick={() => void create()}
        >
          {busy === "create" ? "Saving…" : "Save subscription"}
        </button>
      </div>
      <p className="v1-subtle v1-fs-xs">
        Subscriptions group xray profiles for the Center and client exports. The
        catalog validates ids (generated), profile references and the RFC3339
        expiry; a refused subscription never persists. Removal requires an
        explicit confirm click.
      </p>
    </PageFrame>
  );
}

export const ServicesSubareaSpecs: Record<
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
  P059: {
    endpoint: "/api/v1/sites",
    columns: [
      { key: "hostname", label: "Hostname" },
      { key: "backend", label: "Backend" },
      { key: "tls", label: "TLS" },
    ],
  },
  P060: {
    endpoint: "/api/v1/cert",
    columns: [
      { key: "domain", label: "Domain" },
      { key: "issuer", label: "Issuer" },
      { key: "expires", label: "Expires" },
    ],
  },
  P061: {
    endpoint: "/api/v1/pki",
    columns: [
      { key: "ca", label: "CA" },
      { key: "type", label: "Type" },
      { key: "issued", label: "Issued" },
    ],
  },
  P062: {
    endpoint: "/api/v1/aaa",
    columns: [
      { key: "server", label: "Server" },
      { key: "method", label: "Method" },
      { key: "state", label: "State" },
    ],
  },
  P063: {
    endpoint: "/api/v1/time",
    columns: [
      { key: "source", label: "Source" },
      { key: "offset", label: "Offset" },
      { key: "stratum", label: "Stratum" },
    ],
  },
  P064: {
    endpoint: "/api/v1/telemetry",
    columns: [
      { key: "target", label: "Target" },
      { key: "type", label: "Type" },
      { key: "last_seen", label: "Last seen" },
    ],
  },
  P065: {
    endpoint: "/api/v1/upnp",
    columns: [
      { key: "service", label: "Service" },
      { key: "rule", label: "Rule" },
      { key: "last_use", label: "Last use" },
    ],
  },
  P066: {
    endpoint: "/api/v1/portal",
    columns: [
      { key: "profile", label: "Profile" },
      { key: "method", label: "Method" },
      { key: "clients", label: "Clients" },
    ],
  },
};

export function ServicesSubareaStub({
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
      blocker="This services area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}
