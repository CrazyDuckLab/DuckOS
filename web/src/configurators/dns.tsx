/**
 * DuckOS V1 — DNS / DHCP area configurators (P053–P057).
 *
 * P053 DNS Resolver: real settings editor. Reads the committed DNS
 * state from /api/v1/config and submits changes as a canonical Safe
 * Apply intent (dns.upstreams / dns.policy / dns.zone objects). The
 * runtime effect (dnsmasq + nftables leak protection) and the readback
 * land through the same transaction as every other network change.
 * P057 DHCP Leases is read-only via /overview.interfaces.
 */
import { useCallback, useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { listDhcpLeases, type DhcpLeases } from "../api";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { DataTable } from "../components/forms/Table";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { FilterBar } from "../components/forms/Table";
import { UnsupportedFeature } from "../components/UnsupportedFeature";
import { leaseToInspector } from "../components/inspector/selectors";
import { usePrefs } from "../state/store";
import { useSafeApply } from "../state/safeApply";
import { useLocale } from "../i18n/useLocale";
import { v4t } from "../i18n/v4-strings";
import type { ConfigIntent } from "../api/types";
import type { Overview } from "../../../shared/api/types";

interface DnsConfigShape {
  dns?: {
    upstreams?: string[];
    records?: Array<{ name?: string; address?: string }>;
    leakProtection?: { mode?: string };
  };
  interfaces?: Array<{
    id?: string;
    role?: string;
    addresses?: string[];
    dhcpServer?: { reservations?: Array<Record<string, unknown>> };
  }>;
}

const isIPv4 = (s: string) =>
  /^\d{1,3}(\.\d{1,3}){3}$/.test(s) &&
  s.split(".").every((o) => Number(o) <= 255);
const isIPv6 = (s: string) => s.includes(":") && /^[0-9a-fA-F:]+$/.test(s);

function validResolver(v: string): boolean {
  return (isIPv4(v) || isIPv6(v)) && !v.startsWith("0.") && v !== "::";
}

function recordNameValid(v: string): boolean {
  return (
    v.length > 0 &&
    v.length <= 253 &&
    /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/.test(v)
  );
}

export function DnsResolverPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const locale = useLocale();
  const safeApply = useSafeApply(client);
  const [cfg, setCfg] = useState<FetchResult<unknown> | null>(null);
  const [upstreams, setUpstreams] = useState<string[]>([]);
  const [upstreamDraft, setUpstreamDraft] = useState("");
  const [records, setRecords] = useState<
    Array<{ name: string; address: string }>
  >([]);
  const [recordDraft, setRecordDraft] = useState({ name: "", address: "" });
  const [policy, setPolicy] = useState("off");
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);

  const load = useCallback(
    (ctl: AbortController) =>
      client.fetchConfig({ signal: ctl.signal }).then((r) => {
        setCfg(r);
        if (r.ok) {
          // /api/v1/config returns CurrentNetworkConfig: the typed
          // network.Config lives under `configuration`.
          const doc = (r.data ?? {}) as { configuration?: DnsConfigShape };
          const shape = doc.configuration ?? (r.data as DnsConfigShape);
          const dns = shape.dns ?? {};
          setUpstreams(dns.upstreams ?? []);
          setRecords(
            (dns.records ?? []).map((x) => ({
              name: String(x.name ?? ""),
              address: String(x.address ?? ""),
            })),
          );
          setPolicy(dns.leakProtection?.mode ?? "off");
        }
      }),
    [client],
  );
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl);
    void safeApply.refreshStatus();
    return () => ctl.abort();
  }, [load]);

  const phase = safeApply.state.phase;
  const remaining = safeApply.state.remainingSeconds ?? 0;

  const addUpstream = () => {
    const v = upstreamDraft.trim();
    setError(null);
    if (!validResolver(v)) {
      setError(v4t(locale, "dnsEditor.errUpstream"));
      return;
    }
    if (upstreams.includes(v)) {
      setError(v4t(locale, "dnsEditor.errDuplicate"));
      return;
    }
    if (upstreams.length >= 16) {
      setError(v4t(locale, "dnsEditor.errTooMany"));
      return;
    }
    setUpstreams([...upstreams, v]);
    setUpstreamDraft("");
  };

  const addRecord = () => {
    const name = recordDraft.name.trim().toLowerCase();
    const address = recordDraft.address.trim();
    setError(null);
    if (!recordNameValid(name)) {
      setError(v4t(locale, "dnsEditor.errName"));
      return;
    }
    if (!validResolver(address)) {
      setError(v4t(locale, "dnsEditor.errAddress"));
      return;
    }
    if (records.some((r) => r.name === name)) {
      setError(v4t(locale, "dnsEditor.errDuplicate"));
      return;
    }
    if (records.length >= 256) {
      setError(v4t(locale, "dnsEditor.errTooManyRecords"));
      return;
    }
    setRecords([...records, { name, address }]);
    setRecordDraft({ name: "", address: "" });
  };

  const buildIntent = (): ConfigIntent => {
    // The dns.zone compose is a per-record UPSERT: a record absent from
    // the intent is UNCHANGED, so removing a row from the draft must
    // emit an explicit DELETE for it (id = the record name), or the
    // composed candidate equals committed and the apply is refused with
    // "candidate has no changes" (live witness: the records cleanup
    // probe — a page remove never reached the backend).
    const committedDns = (
      cfg?.ok
        ? ((cfg.data as { configuration?: DnsConfigShape })?.configuration ??
          (cfg.data as DnsConfigShape))
        : null
    )?.dns;
    const draftNames = new Set(records.map((r) => r.name));
    const deletes = (committedDns?.records ?? [])
      .filter((x) => !draftNames.has(String(x.name ?? "")))
      .map((x) => ({
        kind: "dns.zone" as const,
        id: String(x.name ?? ""),
        desired: null,
      }));
    return {
      objects: [
        { kind: "dns.upstreams", desired: { upstreams } },
        { kind: "dns.policy", desired: { mode: policy } },
        ...deletes,
        ...records.map((r) => ({ kind: "dns.zone" as const, desired: r })),
      ],
    };
  };

  // The committed baseline: /api/v1/config nests the typed config
  // under `configuration` (the load() unwrap below handles it — the
  // dirty computation must unwrap the SAME way, or the baseline is a
  // phantom empty config and the editor goes inert after the first
  // draft edit that happens to match it: live witness — removing the
  // last record disabled Validate & apply forever, the record
  // unremovable through the page).
  const current = (
    cfg?.ok
      ? ((cfg.data as { configuration?: DnsConfigShape })?.configuration ??
        (cfg.data as DnsConfigShape))
      : null
  )?.dns;
  const dirty =
    JSON.stringify({
      u: upstreams.slice().sort(),
      p: policy,
      r: records
        .slice()
        .sort((a: { name: string }, b: { name: string }) =>
          a.name.localeCompare(b.name),
        ),
    }) !==
    JSON.stringify({
      u: (current?.upstreams ?? []).slice().sort(),
      p: current?.leakProtection?.mode ?? "off",
      r: (current?.records ?? [])
        .map((x) => ({
          name: String(x.name ?? ""),
          address: String(x.address ?? ""),
        }))
        .sort((a: { name: string }, b: { name: string }) =>
          a.name.localeCompare(b.name),
        ),
    });

  const applyNow = async () => {
    setNote(null);
    setError(null);
    const r = await safeApply.diffAndApply(buildIntent(), {
      note: "dns editor",
    });
    if (!r.ok) {
      setError(r.message ?? "apply refused");
    } else {
      setNote(v4t(locale, "dnsEditor.applied"));
    }
  };

  const confirmNow = async () => {
    const r = await safeApply.confirm();
    if (r.ok) {
      setNote(v4t(locale, "dnsEditor.confirmed"));
      await load(new AbortController());
    }
  };

  const rollbackNow = async () => {
    await safeApply.rollback("operator rollback from DNS editor");
    setNote(v4t(locale, "dnsEditor.rolledBack"));
    await load(new AbortController());
  };

  const phasePill = () => {
    if (phase === "awaiting-confirmation")
      return (
        <span className="v4-pill" data-kind="warn">
          {v4t(locale, "dnsEditor.phasePending")}{" "}
          {remaining > 0 ? `(${remaining}s)` : ""}
        </span>
      );
    if (phase === "failed")
      return (
        <span className="v4-pill" data-kind="bad">
          {v4t(locale, "dnsEditor.phaseFailed")}
        </span>
      );
    if (phase === "applied")
      return (
        <span className="v4-pill" data-kind="good">
          {v4t(locale, "dnsEditor.phaseApplied")}
        </span>
      );
    if (phase === "rolled-back")
      return (
        <span className="v4-pill" data-kind="warn">
          {v4t(locale, "dnsEditor.phaseRolledBack")}
        </span>
      );
    return null;
  };

  if (!cfg)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!cfg.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={cfg.reason === "missing" ? "missing-contract" : "error"}
          body={cfg.message}
        />
      </PageFrame>
    );

  return (
    <PageFrame page={page} bundle={bundle}>
      {(error || note) && (
        <div
          className="v4-banner"
          data-kind={error ? "bad" : "warn"}
          role="status"
        >
          {error ?? note}
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[
          {
            key: v4t(locale, "dnsEditor.evUpstreams"),
            value: upstreams.length,
          },
          { key: v4t(locale, "dnsEditor.evRecords"), value: records.length },
          { key: v4t(locale, "dnsEditor.evPolicy"), value: policy },
        ]}
      />

      <div className="v4-card">
        <div className="card-head">
          <h3>{v4t(locale, "dnsEditor.upstreamsTitle")}</h3>
          <span className="meta">{upstreams.length}</span>
        </div>
        {upstreams.length === 0 ? (
          <p className="v4-mute">{v4t(locale, "dnsEditor.upstreamsEmpty")}</p>
        ) : (
          <div className="v4-table-wrap">
            <table className="v4-table">
              <thead>
                <tr>
                  <th>{v4t(locale, "dnsEditor.colUpstream")}</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {upstreams.map((u) => (
                  <tr key={u}>
                    <td className="v4-mono">{u}</td>
                    <td>
                      <button
                        type="button"
                        className="button"
                        disabled={phase !== "idle"}
                        onClick={() =>
                          setUpstreams(upstreams.filter((x) => x !== u))
                        }
                      >
                        {v4t(locale, "dnsEditor.remove")}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div className="v4-row" style={{ marginTop: 8 }}>
          <input
            type="text"
            placeholder="9.9.9.9"
            value={upstreamDraft}
            onChange={(e) => setUpstreamDraft(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") addUpstream();
            }}
          />
          <button
            type="button"
            className="button"
            disabled={phase !== "idle"}
            onClick={addUpstream}
          >
            {v4t(locale, "dnsEditor.addUpstream")}
          </button>
        </div>
      </div>

      <div className="v4-card">
        <div className="card-head">
          <h3>{v4t(locale, "dnsEditor.recordsTitle")}</h3>
          <span className="meta">{records.length}</span>
        </div>
        {records.length === 0 ? (
          <p className="v4-mute">{v4t(locale, "dnsEditor.recordsEmpty")}</p>
        ) : (
          <div className="v4-table-wrap">
            <table className="v4-table">
              <thead>
                <tr>
                  <th>{v4t(locale, "dnsEditor.colName")}</th>
                  <th>{v4t(locale, "dnsEditor.colAddress")}</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {records.map((r) => (
                  <tr key={r.name}>
                    <td className="v4-mono">{r.name}</td>
                    <td className="v4-mono">{r.address}</td>
                    <td>
                      <button
                        type="button"
                        className="button"
                        disabled={phase !== "idle"}
                        onClick={() =>
                          setRecords(records.filter((x) => x.name !== r.name))
                        }
                      >
                        {v4t(locale, "dnsEditor.remove")}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div className="v4-row" style={{ marginTop: 8 }}>
          <input
            type="text"
            placeholder="nas.lan"
            value={recordDraft.name}
            onChange={(e) =>
              setRecordDraft({ ...recordDraft, name: e.target.value })
            }
          />
          <input
            type="text"
            placeholder="10.50.0.20"
            value={recordDraft.address}
            onChange={(e) =>
              setRecordDraft({ ...recordDraft, address: e.target.value })
            }
          />
          <button
            type="button"
            className="button"
            disabled={phase !== "idle"}
            onClick={addRecord}
          >
            {v4t(locale, "dnsEditor.addRecord")}
          </button>
        </div>
      </div>

      <div className="v4-card">
        <div className="card-head">
          <h3>{v4t(locale, "dnsEditor.policyTitle")}</h3>
        </div>
        <div className="v4-form-row">
          <label htmlFor="dns-policy">
            {v4t(locale, "dnsEditor.policyLabel")}
          </label>
          <select
            id="dns-policy"
            value={policy}
            disabled={phase !== "idle"}
            onChange={(e) => setPolicy(e.target.value)}
          >
            <option value="off">{v4t(locale, "dnsEditor.policyOff")}</option>
            <option value="redirect">
              {v4t(locale, "dnsEditor.policyRedirect")}
            </option>
          </select>
        </div>
        <p className="v4-mute">{v4t(locale, "dnsEditor.policyHint")}</p>
      </div>

      {(phase === "applied" || phase === "rolled-back") && (
        <div className="v4-row" style={{ marginTop: 8 }}>
          <button
            type="button"
            className="button"
            data-testid="dns-continue"
            onClick={() => safeApply.reset()}
          >
            Continue editing
          </button>
        </div>
      )}

      <div className="v4-card">
        <div className="v4-row">
          <button
            type="button"
            className="button button-primary"
            disabled={!dirty || phase !== "idle"}
            onClick={applyNow}
          >
            {phase === "diffing" || phase === "applying"
              ? v4t(locale, "dnsEditor.applying")
              : v4t(locale, "dnsEditor.validateApply")}
          </button>
          {phase === "awaiting-confirmation" && (
            <>
              <button
                type="button"
                className="button button-primary"
                disabled={
                  remaining <= 0 ||
                  // Server-authoritative actions: Confirm only when the
                  // backend allows it for this transaction (empty list
                  // falls back to the phase itself).
                  !(
                    (safeApply.state.transaction?.supportedActions.length ??
                      0) === 0 ||
                    safeApply.state.transaction?.supportedActions.includes(
                      "confirm",
                    )
                  )
                }
                onClick={confirmNow}
              >
                {remaining > 0
                  ? `${v4t(locale, "dnsEditor.confirm")} (${remaining}s)`
                  : v4t(locale, "dnsEditor.windowExpired")}
              </button>
              <button type="button" className="button" onClick={rollbackNow}>
                {v4t(locale, "dnsEditor.rollback")}
              </button>
            </>
          )}
          {phasePill()}
          {safeApply.state.connectionError && (
            <span className="v4-pill" data-kind="bad">
              {safeApply.state.connectionError}
            </span>
          )}
        </div>
        <p className="v4-subtle v4-fs-xs">
          {v4t(locale, "dnsEditor.safeApplyHint")}
        </p>
      </div>
    </PageFrame>
  );
}

export function DhcpLeasesPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<Overview> | null>(null);
  const [query, setQuery] = useState("");
  // beta.4: /api/v1/dhcp/leases is wired to the agent's
  // dnsmasq lease reader. When the feed is available we show
  // the real lease table; when it is not (older agent), we
  // fall back to the derived per-interface view and say so.
  // Hooks stay above the early returns: a conditional hook count is a
  // render crash (React #310, installed witness on duck-lab-a).
  const [leases, setLeases] = useState<DhcpLeases | null>(null);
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
  useEffect(() => {
    const ctl = new AbortController();
    listDhcpLeases(client.token(), ctl.signal)
      .then(setLeases)
      .catch(() => setLeases(null));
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

  const observed = result.data.interfaces
    .filter((i) => i.addresses.some((a) => a.family === "ipv4"))
    .map((i) => ({
      iface: i.name,
      mac: i.mac,
      address: i.addresses.find((a) => a.family === "ipv4")?.address ?? "—",
      state: i.state,
    }))
    .filter(
      (r) =>
        !query ||
        `${r.iface} ${r.mac} ${r.address}`
          .toLowerCase()
          .includes(query.toLowerCase()),
    );

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={
          leases
            ? [
                { key: "observed leases", value: leases.leases.length },
                { key: "leases source", value: leases.source },
                ...(leases.error
                  ? [{ key: "source error", value: leases.error }]
                  : []),
              ]
            : [
                { key: "observed leases (derived)", value: observed.length },
                {
                  key: "leases source",
                  value: "derived from /overview.interfaces",
                },
              ]
        }
        observedAt={result.data.observedAt}
      />
      <FilterBar
        value={query}
        onChange={setQuery}
        placeholder="Filter derived leases"
        right={
          <span className="v1-subtle v1-fs-xs">{observed.length} rows</span>
        }
      />
      <DataTable
        rows={
          leases
            ? leases.leases
                .map((l) => ({
                  iface: l.hostname || "—",
                  mac: l.mac,
                  address: l.ip,
                  state: "active",
                  expiry: l.expiry,
                }))
                .filter(
                  (r) =>
                    !query ||
                    `${r.iface} ${r.mac} ${r.address}`
                      .toLowerCase()
                      .includes(query.toLowerCase()),
                )
            : observed
        }
        rowKey={(r) => `${r.iface}-${r.mac}`}
        pageSize={25}
        selectedRowKey={selectedKey}
        onRowClick={(row) => {
          dispatch({
            type: "selectObject",
            object: leaseToInspector(page.id, {
              ip: String(row.address ?? ""),
              mac: String(row.mac ?? ""),
              hostname: String(row.iface ?? ""),
              iface: String(row.iface ?? ""),
              expiresAt: null,
            }),
          });
        }}
        columns={[
          {
            key: "iface",
            label: "Interface",
            render: (r: Record<string, unknown>) => (
              <strong>{String(r.iface ?? "—")}</strong>
            ),
          },
          {
            key: "mac",
            label: "MAC",
            mono: true,
            render: (r: Record<string, unknown>) => String(r.mac ?? "—"),
          },
          {
            key: "address",
            label: "Address",
            mono: true,
            render: (r: Record<string, unknown>) => String(r.address ?? "—"),
          },
          {
            key: "state",
            label: "Admin state",
            render: (r: Record<string, unknown>) => {
              const state = String(r.state ?? "unknown");
              return (
                <span
                  className="v1-pill"
                  data-state={state.toLowerCase() === "up" ? "good" : "warn"}
                >
                  {state}
                </span>
              );
            },
          },
        ]}
        emptyState="No derived leases."
      />
      <p className="v1-subtle v1-fs-xs">
        A typed leases endpoint would expose MAC, hostname, lease age, and
        reservation status. Until then this view derives the same shape from
        /overview.interfaces and flags its derivation.
      </p>
    </PageFrame>
  );
}

export const DnsSubareaSpecs: Record<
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
  P054: {
    endpoint: "/api/v1/dns/zones",
    columns: [
      { key: "zone", label: "Zone" },
      { key: "type", label: "Record type" },
      { key: "value", label: "Value" },
    ],
  },
  P055: {
    endpoint: "/api/v1/dns/policies",
    columns: [
      { key: "policy", label: "Policy" },
      { key: "action", label: "Action" },
      { key: "target", label: "Target" },
    ],
  },
  P056: {
    endpoint: "/api/v1/dhcp/scopes",
    columns: [
      { key: "scope", label: "Scope" },
      { key: "pool", label: "Pool" },
      { key: "lease_count", label: "Lease count" },
    ],
  },
};

export function DnsSubareaStub({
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
      blocker="This DNS/DHCP area is registered in the V1 catalog but the typed API it needs is not exposed yet. The UI stays empty on purpose — no fake data, no fake success. Once the contract lands, the table renders the columns below."
    />
  );
}
