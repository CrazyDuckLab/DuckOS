/**
 * WAN pages — uplinks, mobile modems, failover, path quality, DDNS.
 * P017 (WAN Connections) and P019 (Multi-WAN / Failover) wired to the
 * real /overview and /multiwan APIs. Renders V4 chrome only.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Locale } from "../i18n/messages";
import { V4PageFrame } from "../components/PageFrame";
import { v4t } from "../i18n/v4-strings";
import {
  fetchWanStatus,
  listWanProviders,
  type WanProvidersDoc,
  type WanStatusDoc,
} from "../api";
import type { Overview } from "../../../shared/api/types";
import type { PageMeta } from "../pages/registry";

function useLocale(): Locale {
  if (typeof document === "undefined") return "en";
  const html = document.documentElement.getAttribute("data-locale");
  if (html === "ru" || html === "de" || html === "es" || html === "en")
    return html;
  const shell = document
    .querySelector(".duck-shell")
    ?.getAttribute("data-locale");
  if (shell === "ru" || shell === "de" || shell === "es" || shell === "en")
    return shell;
  return "en";
}

/* — P017 WAN Connections — */
export function WanConnectionsPage({
  page,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [overview, setOverview] = useState<FetchResult<Overview> | null>(null);
  const [query, setQuery] = useState("");
  const [providers, setProviders] = useState<WanProvidersDoc | null>(null);
  const [wanStatus, setWanStatus] = useState<WanStatusDoc | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchOverview({ signal: ctl.signal }).then(setOverview);
    // beta.4: staged configuration + kernel observation. Both
    // feeds are optional: an older agent simply keeps the
    // page on its overview-derived view.
    listWanProviders(client.token(), ctl.signal)
      .then(setProviders)
      .catch(() => setProviders(null));
    fetchWanStatus(client.token(), ctl.signal)
      .then(setWanStatus)
      .catch(() => setWanStatus(null));
    return () => ctl.abort();
  }, [client]);

  if (!overview) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>{v4t(locale, "sys.loading")}</h3>
        </div>
      </V4PageFrame>
    );
  }
  if (!overview.ok) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>
            {overview.reason === "missing"
              ? v4t(locale, "sys.contractMissing")
              : v4t(locale, "sys.error")}
          </h3>
          <p>{overview.message}</p>
        </div>
      </V4PageFrame>
    );
  }
  const data: Overview = overview.data;
  const uplinks: Overview["interfaces"] = data.interfaces;
  const filtered = uplinks.filter(
    (u) =>
      !query ||
      `${u.name} ${u.mac} ${u.state}`
        .toLowerCase()
        .includes(query.toLowerCase()),
  );
  const defaultRoute = data.routes.find(
    (r) => r.destination === "default" || r.destination === "0.0.0.0/0",
  );
  return (
    <V4PageFrame page={page} locale={locale}>
      <div className="v4-page-section">
        <div className="v4-toolbar">
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={v4t(locale, "pageWan.findUplink")}
            className="v4-input-search"
          />
          <span className="v4-subtle v4-fs-xs">
            {filtered.length}{" "}
            {v4t(
              locale,
              "chrome.ofTotal",
              filtered.length,
              uplinks.length,
            ).replace(/^\d+\s*/, "")}
          </span>
        </div>
        {providers && providers.providers.length > 0 && (
          <p className="v4-mute v4-fs-s">
            {providers.providers.length} staged WAN provider(s):{" "}
            {providers.providers
              .map((p) => `${p.id} (${p.mode}, ${p.link})`)
              .join(", ")}
            {" — "}
            {providers.note}
          </p>
        )}
        {wanStatus && (
          <p className="v4-mute v4-fs-s">
            Observed:{" "}
            {wanStatus.observations
              .map((o) => `${o.link}=${o.up ? "up" : "down"}`)
              .join(", ") || "no links"}
          </p>
        )}
        {defaultRoute && (
          <p className="v4-mute v4-fs-s">
            {v4t(locale, "pageWan.defaultGateway")}{" "}
            <span className="v4-mono">{defaultRoute.gateway || "—"}</span>{" "}
            {v4t(locale, "pageWan.via")}{" "}
            <span className="v4-mono">{defaultRoute.device || "—"}</span>
          </p>
        )}
        <div className="v4-table-wrap">
          <table className="v4-table">
            <thead>
              <tr>
                <th>{v4t(locale, "pageWan.colInterface")}</th>
                <th>{v4t(locale, "pageWan.colState")}</th>
                <th>{v4t(locale, "pageWan.colIPv4")}</th>
                <th>{v4t(locale, "pageWan.colIPv6")}</th>
                <th>{v4t(locale, "pageWan.colMTU")}</th>
              </tr>
            </thead>
            <tbody>
              {filtered.length === 0 ? (
                <tr>
                  <td colSpan={5} className="table-empty">
                    {v4t(locale, "pageWan.noMatch")}
                  </td>
                </tr>
              ) : (
                filtered.map((u) => (
                  <tr key={u.index}>
                    <td>{u.name}</td>
                    <td>
                      <span
                        className="v4-status-pill"
                        data-tone={
                          u.state.toLowerCase() === "up" ? "good" : "warn"
                        }
                      >
                        {u.state}
                      </span>
                    </td>
                    <td className="v4-mono">
                      {u.addresses.find((a) => a.family === "ipv4")?.address ??
                        "—"}
                    </td>
                    <td className="v4-mono">
                      {u.addresses.find((a) => a.family === "ipv6")?.address ??
                        "—"}
                    </td>
                    <td className="v4-mono">{u.mtu}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </V4PageFrame>
  );
}

/* — P019 Multi-WAN / Failover — wired to /api/v1/multiwan and
   /api/v1/multiwan/topology (read + full topology replacement) — */

type MultiwanMember = {
  id: string;
  interfaceId: string;
  gateway?: string;
  weight: number;
};

type MultiwanProbe = {
  target: string;
  member?: string;
  method: string;
  timeout: number;
};

type MultiwanGroup = {
  id: string;
  name: string;
  strategy: string;
  members: MultiwanMember[];
  probes: MultiwanProbe[];
  interval: number;
  table: number;
  primary?: string;
  selector?: string;
};

type MultiwanTopology = {
  schemaVersion: string;
  groups: MultiwanGroup[];
};

type MultiwanSelection = {
  groupId: string;
  memberId: string;
  interface: string;
  reason: string;
  health: string;
};

export function MultiwanPage({
  page,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [editing, setEditing] = useState<MultiwanGroup[] | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [savedOk, setSavedOk] = useState(false);

  const load = (signal?: AbortSignal) => {
    client.fetchMultiwan({ signal }).then(setResult);
  };
  useEffect(() => {
    const ctl = new AbortController();
    load(ctl.signal);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!result) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>{v4t(locale, "sys.loading")}</h3>
        </div>
      </V4PageFrame>
    );
  }
  if (!result.ok) {
    return (
      <V4PageFrame page={page} locale={locale}>
        <div className="duck-empty">
          <h3>
            {result.reason === "missing"
              ? v4t(locale, "sys.contractMissing")
              : v4t(locale, "sys.error")}
          </h3>
          <p>{result.message}</p>
        </div>
      </V4PageFrame>
    );
  }
  const data = result.data as {
    configurationAvailable?: boolean;
    topology?: MultiwanTopology;
    selections?: Record<string, MultiwanSelection>;
    health?: Record<string, string>;
    probeQuality?: Record<
      string,
      { probes: number; failures: number; lossPercent: number; rttUs?: number }
    >;
  };
  const groups = data.topology?.groups ?? [];
  const selections = data.selections ?? {};
  const health = data.health ?? {};
  // Recorded-probe telemetry per member. Absent from the payload when
  // the host has no evaluator — the columns then render "—" honestly
  // instead of fabricating zeros.
  const quality = data.probeQuality ?? {};
  const fmtRtt = (rttUs?: number) => {
    if (!rttUs || rttUs <= 0) return "—";
    return rttUs >= 1000 ? `${(rttUs / 1000).toFixed(1)} ms` : `${rttUs} µs`;
  };

  const startEdit = () => {
    setSavedOk(false);
    setSaveError(null);
    setEditing(
      groups.length > 0
        ? JSON.parse(JSON.stringify(groups))
        : [
            {
              id: "wan-group",
              name: "primary",
              strategy: "active-backup",
              interval: 10_000_000_000,
              table: 10100,
              primary: "wan-1",
              selector: "",
              members: [
                { id: "wan-1", interfaceId: "", gateway: "", weight: 10 },
                { id: "wan-2", interfaceId: "", gateway: "", weight: 5 },
              ],
              probes: [],
            },
          ],
    );
  };

  const save = async () => {
    if (!editing) return;
    setSaving(true);
    setSaveError(null);
    setSavedOk(false);
    // The server owns validation (422 on invalid topology); the UI
    // never invents success before the backend confirms.
    const topology: MultiwanTopology = {
      schemaVersion: "1",
      groups: editing,
    };
    const res = await client.updateMultiWanTopology(topology);
    setSaving(false);
    if (res.ok) {
      setSavedOk(true);
      setEditing(null);
      load();
    } else {
      setSaveError(res.message || `HTTP ${res.status ?? "error"}`);
    }
  };

  const patchGroup = (gi: number, patch: Partial<MultiwanGroup>) => {
    setEditing((prev) => {
      if (!prev) return prev;
      const next = JSON.parse(JSON.stringify(prev)) as MultiwanGroup[];
      next[gi] = { ...next[gi], ...patch };
      return next;
    });
  };
  const patchMember = (
    gi: number,
    mi: number,
    patch: Partial<MultiwanMember>,
  ) => {
    setEditing((prev) => {
      if (!prev) return prev;
      const next = JSON.parse(JSON.stringify(prev)) as MultiwanGroup[];
      next[gi].members[mi] = { ...next[gi].members[mi], ...patch };
      return next;
    });
  };
  const patchProbe = (
    gi: number,
    pi: number,
    patch: Partial<MultiwanProbe>,
  ) => {
    setEditing((prev) => {
      if (!prev) return prev;
      const next = JSON.parse(JSON.stringify(prev)) as MultiwanGroup[];
      next[gi].probes[pi] = { ...next[gi].probes[pi], ...patch };
      return next;
    });
  };

  return (
    <V4PageFrame page={page} locale={locale}>
      <div className="v4-page-section">
        <div className="v4-card">
          <div className="v4-card-head">
            <h3>{v4t(locale, "pageMultiwan.topology")}</h3>
            <button
              className="v4-btn"
              type="button"
              onClick={startEdit}
              disabled={saving || data.configurationAvailable !== true}
            >
              {v4t(locale, "pageMultiwan.edit")}
            </button>
          </div>
          {data.configurationAvailable !== true && (
            <p className="v4-mute" role="status">
              {v4t(locale, "pageMultiwan.runtimeUnavailable")}
            </p>
          )}
          {savedOk && (
            <p className="v4-mute">{v4t(locale, "pageMultiwan.savedOk")}</p>
          )}
          {saveError && (
            <p className="v4-mute" role="alert">
              {v4t(locale, "pageMultiwan.saveFailed")} {saveError}
            </p>
          )}
          {groups.length === 0 ? (
            <p className="v4-mute">{v4t(locale, "pageMultiwan.noGroups")}</p>
          ) : (
            groups.map((g) => {
              const sel = selections[g.id];
              return (
                <div key={g.id} className="v4-table-wrap">
                  <h4 className="v4-mono">
                    {g.name} · {g.strategy} ·{" "}
                    {v4t(locale, "pageMultiwan.table")} {g.table}
                  </h4>
                  <table className="v4-table">
                    <thead>
                      <tr>
                        <th>{v4t(locale, "pageMultiwan.colMember")}</th>
                        <th>{v4t(locale, "pageMultiwan.colInterface")}</th>
                        <th>{v4t(locale, "pageMultiwan.colGateway")}</th>
                        <th>{v4t(locale, "pageMultiwan.colWeight")}</th>
                        <th>{v4t(locale, "pageMultiwan.health")}</th>
                        <th>{v4t(locale, "pageMultiwan.colLoss")}</th>
                        <th>{v4t(locale, "pageMultiwan.colRtt")}</th>
                        <th>{v4t(locale, "pageMultiwan.colSelected")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {g.members.map((m) => (
                        <tr key={m.id}>
                          <td className="v4-mono">
                            {m.id}
                            {g.primary === m.id ? " ★" : ""}
                          </td>
                          <td className="v4-mono">{m.interfaceId}</td>
                          <td className="v4-mono">{m.gateway || "—"}</td>
                          <td>{m.weight}</td>
                          <td>{health[m.id] ?? "unknown"}</td>
                          <td data-testid={`probe-loss-${m.id}`}>
                            {quality[m.id]
                              ? `${quality[m.id].lossPercent}%`
                              : "—"}
                          </td>
                          <td data-testid={`probe-rtt-${m.id}`}>
                            {fmtRtt(quality[m.id]?.rttUs)}
                          </td>
                          <td>
                            {sel?.memberId === m.id ? (
                              <span
                                className="v4-status-pill"
                                data-tone={sel.health === "ok" ? "ok" : "warn"}
                              >
                                {sel.health}
                              </span>
                            ) : (
                              "—"
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                  {sel && (
                    <p className="v4-mute">
                      {v4t(locale, "pageMultiwan.colReason")}: {sel.reason}
                    </p>
                  )}
                  {g.probes.length > 0 && (
                    <table className="v4-table">
                      <thead>
                        <tr>
                          <th>{v4t(locale, "pageMultiwan.colTarget")}</th>
                          <th>{v4t(locale, "pageMultiwan.colMethod")}</th>
                          <th>{v4t(locale, "pageMultiwan.colBoundTo")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {g.probes.map((pr, i) => (
                          <tr key={i}>
                            <td className="v4-mono">{pr.target}</td>
                            <td>{pr.method}</td>
                            <td className="v4-mono">{pr.member || "group"}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              );
            })
          )}
        </div>
      </div>

      {editing && (
        <div className="v4-page-section">
          <div className="v4-card">
            <div className="v4-card-head">
              <h3>{v4t(locale, "pageMultiwan.edit")}</h3>
              <div>
                <button
                  className="v4-btn"
                  type="button"
                  onClick={save}
                  disabled={saving}
                >
                  {v4t(locale, "pageMultiwan.save")}
                </button>{" "}
                <button
                  className="v4-btn"
                  type="button"
                  onClick={() => setEditing(null)}
                  disabled={saving}
                >
                  {v4t(locale, "pageMultiwan.cancel")}
                </button>
              </div>
            </div>
            <p className="v4-mute">
              {v4t(locale, "pageMultiwan.confirmReplace")}
            </p>
            {editing.map((g, gi) => (
              <div key={gi} className="v4-table-wrap">
                <label>
                  {v4t(locale, "pageMultiwan.strategy")}{" "}
                  <select
                    value={g.strategy}
                    onChange={(e) =>
                      patchGroup(gi, { strategy: e.target.value })
                    }
                  >
                    <option value="active-backup">active-backup</option>
                    <option value="active-active">active-active</option>
                  </select>
                </label>{" "}
                <label>
                  {v4t(locale, "pageMultiwan.primary")}{" "}
                  <select
                    value={g.primary ?? ""}
                    onChange={(e) =>
                      patchGroup(gi, { primary: e.target.value || undefined })
                    }
                  >
                    <option value="">—</option>
                    {g.members.map((m) => (
                      <option key={m.id} value={m.id}>
                        {m.id}
                      </option>
                    ))}
                  </select>
                </label>{" "}
                <label>
                  {v4t(locale, "pageMultiwan.intervalSeconds")}{" "}
                  <input
                    type="number"
                    min={1}
                    max={60}
                    value={g.interval / 1_000_000_000}
                    onChange={(e) =>
                      patchGroup(gi, {
                        interval:
                          Math.max(1, Number(e.target.value) || 1) *
                          1_000_000_000,
                      })
                    }
                  />
                </label>{" "}
                <label>
                  {v4t(locale, "pageMultiwan.table")}{" "}
                  <input
                    type="number"
                    min={10000}
                    max={10999}
                    value={g.table}
                    onChange={(e) =>
                      patchGroup(gi, { table: Number(e.target.value) || 10000 })
                    }
                  />
                </label>{" "}
                <label>
                  {v4t(locale, "pageMultiwan.selector")}{" "}
                  <input
                    type="text"
                    placeholder="10.0.0.0/8"
                    value={g.selector ?? ""}
                    onChange={(e) =>
                      patchGroup(gi, { selector: e.target.value })
                    }
                  />
                </label>
                <table className="v4-table">
                  <thead>
                    <tr>
                      <th>{v4t(locale, "pageMultiwan.colMember")}</th>
                      <th>{v4t(locale, "pageMultiwan.colInterface")}</th>
                      <th>{v4t(locale, "pageMultiwan.colGateway")}</th>
                      <th>{v4t(locale, "pageMultiwan.colWeight")}</th>
                      <th></th>
                    </tr>
                  </thead>
                  <tbody>
                    {g.members.map((m, mi) => (
                      <tr key={mi}>
                        <td>
                          <input
                            value={m.id}
                            onChange={(e) =>
                              patchMember(gi, mi, { id: e.target.value })
                            }
                          />
                        </td>
                        <td>
                          <input
                            value={m.interfaceId}
                            onChange={(e) =>
                              patchMember(gi, mi, {
                                interfaceId: e.target.value,
                              })
                            }
                          />
                        </td>
                        <td>
                          <input
                            value={m.gateway ?? ""}
                            onChange={(e) =>
                              patchMember(gi, mi, { gateway: e.target.value })
                            }
                          />
                        </td>
                        <td>
                          <input
                            type="number"
                            min={1}
                            value={m.weight}
                            onChange={(e) =>
                              patchMember(gi, mi, {
                                weight: Number(e.target.value) || 1,
                              })
                            }
                          />
                        </td>
                        <td>
                          <button
                            className="v4-btn"
                            type="button"
                            onClick={() =>
                              setEditing((prev) => {
                                if (!prev) return prev;
                                const next = JSON.parse(
                                  JSON.stringify(prev),
                                ) as MultiwanGroup[];
                                next[gi].members.splice(mi, 1);
                                return next;
                              })
                            }
                          >
                            {v4t(locale, "pageMultiwan.remove")}
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <button
                  className="v4-btn"
                  type="button"
                  onClick={() =>
                    setEditing((prev) => {
                      if (!prev) return prev;
                      const next = JSON.parse(
                        JSON.stringify(prev),
                      ) as MultiwanGroup[];
                      next[gi].members.push({
                        id: `wan-${next[gi].members.length + 1}`,
                        interfaceId: "",
                        gateway: "",
                        weight: 1,
                      });
                      return next;
                    })
                  }
                >
                  {v4t(locale, "pageMultiwan.addMember")}
                </button>
                <table className="v4-table">
                  <thead>
                    <tr>
                      <th>{v4t(locale, "pageMultiwan.colTarget")}</th>
                      <th>{v4t(locale, "pageMultiwan.colMethod")}</th>
                      <th>{v4t(locale, "pageMultiwan.colBoundTo")}</th>
                      <th></th>
                    </tr>
                  </thead>
                  <tbody>
                    {g.probes.map((pr, pi) => (
                      <tr key={pi}>
                        <td>
                          <input
                            value={pr.target}
                            onChange={(e) =>
                              patchProbe(gi, pi, { target: e.target.value })
                            }
                          />
                        </td>
                        <td>
                          <select
                            value={pr.method}
                            onChange={(e) =>
                              patchProbe(gi, pi, { method: e.target.value })
                            }
                          >
                            <option value="icmp">icmp</option>
                            <option value="https">https</option>
                          </select>
                        </td>
                        <td>
                          <select
                            value={pr.member ?? ""}
                            onChange={(e) =>
                              patchProbe(gi, pi, {
                                member: e.target.value || undefined,
                              })
                            }
                          >
                            <option value="">group</option>
                            {g.members.map((m) => (
                              <option key={m.id} value={m.id}>
                                {m.id}
                              </option>
                            ))}
                          </select>
                        </td>
                        <td>
                          <button
                            className="v4-btn"
                            type="button"
                            onClick={() =>
                              setEditing((prev) => {
                                if (!prev) return prev;
                                const next = JSON.parse(
                                  JSON.stringify(prev),
                                ) as MultiwanGroup[];
                                next[gi].probes.splice(pi, 1);
                                return next;
                              })
                            }
                          >
                            {v4t(locale, "pageMultiwan.remove")}
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <button
                  className="v4-btn"
                  type="button"
                  onClick={() =>
                    setEditing((prev) => {
                      if (!prev) return prev;
                      const next = JSON.parse(
                        JSON.stringify(prev),
                      ) as MultiwanGroup[];
                      next[gi].probes.push({
                        target: "",
                        method: "icmp",
                        timeout: 5_000_000_000,
                      });
                      return next;
                    })
                  }
                >
                  {v4t(locale, "pageMultiwan.addProbe")}
                </button>
              </div>
            ))}
          </div>
        </div>
      )}
    </V4PageFrame>
  );
}
