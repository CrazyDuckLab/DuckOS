/**
 * DuckOS V1 — Easy mode (V4 redesign).
 *
 * Single-file V4 rewrite. Six pages that read directly from real
 * backend state:
 *
 *   P094 Home         — "Is everything working?" dashboard
 *   P095 Internet     — connection / gateway / DNS
 *   P096 Networks     — LAN + Wi-Fi
 *   P097 Devices      — observed clients
 *   P098 Publish      — published services
 *   P099 Care         — Doctor findings + recovery pointers
 *
 * Easy mode never displays speed / latency / public IP / guest network
 * because those concepts are not exposed by the public API today.
 * Destructive actions always redirect to Full mode.
 */
import { useEffect, useState } from "react";
import {
  type APIClient,
  type FetchResult,
  type HealthPayload,
} from "../api/client";
import type { Overview } from "../../../shared/api/types";
import type { WireguardServerView, XrayServerView } from "../api/types";
import { type Messages, type Locale } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";
import { useLocale } from "../i18n/useLocale";
import { v4t } from "../i18n/v4-strings";
import { Icon } from "../icons";
import { EmptyState } from "./EmptyState";
import { deriveHealth } from "../state/health";

function useOverview(client: APIClient) {
  const [data, setData] = useState<FetchResult<Overview> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchOverview({ signal: ctl.signal }).then(setData);
    return () => ctl.abort();
  }, [client]);
  return data;
}

function useHealth(client: APIClient) {
  const [data, setData] = useState<FetchResult<HealthPayload> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchHealth({}).then(setData);
    return () => ctl.abort();
  }, [client]);
  return data;
}

function useDoctor(client: APIClient) {
  const [data, setData] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchDoctor({}).then(setData);
    return () => ctl.abort();
  }, [client]);
  return data;
}

/* — Easy Home — */

export function EasyHomePage({
  navigate,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (route: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const overview = useOverview(client);
  const doctor = useDoctor(client);
  const health = useHealth(client);
  const ov = overview?.ok ? overview.data : null;

  // Centralized health derivation. No page-local health derivation
  // lives here. See web/src/state/health.ts for the rules.
  const derived = deriveHealth({
    health: health ?? null,
    doctor: doctor ?? null,
    overview: overview ?? null,
  });

  const interfaces = ov?.interfaces ?? [];
  // Easy Mode hides the loopback interface. Full Mode still
  // exposes it (and the user can switch modes without losing
  // any actual device). The exclusion is local to Easy Mode
  // because the loopback is not a real "device" the operator
  // needs to act on.
  const realInterfaces = interfaces.filter((i) => i.name !== "lo");
  const upCount = realInterfaces.filter((i) => i.state === "up").length;
  const totalCount = realInterfaces.length;
  const dnsCount = ov?.dns?.nameservers?.length ?? 0;

  // Headline tone mirrors the centralized derived overall.
  //   - "attention" → warn (Doctor raised findings or overview has issues)
  //   - "unreachable" / "stale" / "incomplete" → unknown (honest, not "good")
  const headlineTone: "warn" | "unknown" =
    derived.overall === "attention" ? "warn" : "unknown";
  const headlineKey =
    derived.overall === "attention"
      ? "easyHome.statusAttention"
      : derived.overall === "unreachable"
        ? "easyHome.statusUnavailable"
        : "easyHome.statusIncomplete";
  const headlineLabel = v4t(locale, headlineKey);
  const headlineIcon = derived.overall === "attention" ? "warn" : "info";

  // System tile — STRICTLY consumed from the centralized verdict.
  // No local positive derivation here. The verdict is the verdict;
  // we don't compute any "everything is verified" condition from
  // individual signals because no production API provides the
  // verified system health evidence that would justify it. Today
  // the verdict enum has no "good" member, so the tile collapses
  // to "warn" only on real attention, else "muted" with the
  // honest incomplete label.
  const systemTileState: "good" | "warn" | "muted" =
    derived.overall === "attention" ? "warn" : "muted";
  const systemStateLabel =
    derived.overall === "attention"
      ? v4t(locale, "easyHome.statusAttention")
      : v4t(locale, "easyHome.statusIncomplete");

  // Internet tile — NO positive derivation. No production API
  // explicitly proves Internet connectivity today, so we MUST NOT
  // claim "Internet is working" / "Internet is verified" from any
  // combination of API reachability, observation freshness, or
  // Doctor success. We surface a neutral pending state and link
  // the user to the Easy Internet page where they can verify
  // connectivity themselves.
  const internetTileState: "warn" | "muted" =
    derived.overall === "attention" ? "warn" : "muted";
  const internetStateLabel =
    derived.overall === "attention"
      ? v4t(locale, "easyHome.statusAttention")
      : v4t(locale, "easyHome.statusInternetIncomplete");

  return (
    <div className="v4-page">
      <div
        className="easy-headline"
        data-tone={headlineTone === "warn" ? "warn" : undefined}
      >
        <div className="h-icon">
          <Icon name={headlineIcon} size={28} />
        </div>
        <div>
          {/* h1: every registry page must own a page heading — the
              traversal h1 contract (route-titles parity) had an empty
              h1 here because the headline was an h2. */}
          <h1 className="easy-headline-title">{headlineLabel}</h1>
          <p className="h-sub">{v4t(locale, "easyHome.subtitle")}</p>
        </div>
        <div className="h-actions">
          <button
            type="button"
            onClick={() => navigate("/easy/care")}
            style={{
              background: "transparent",
              border: "1px solid var(--line)",
              color: "var(--text)",
              padding: "10px 16px",
              borderRadius: "var(--radius-pill)",
              fontWeight: 500,
              cursor: "pointer",
              display: "inline-flex",
              gap: 6,
              alignItems: "center",
              fontFamily: "inherit",
              fontSize: "var(--fs-s)",
            }}
          >
            <Icon name="doctor" size={16} />{" "}
            {v4t(locale, "easyHome.systemOpen")}
          </button>
        </div>
      </div>

      <div className="easy-tiles">
        <EasyTile
          icon="internet"
          title={v4t(locale, "easyHome.internetCard")}
          body={v4t(locale, "easyHome.internetSub")}
          meta={`${v4t(locale, "easy.up")} ${upCount}/${totalCount} · DNS ${dnsCount}`}
          state={internetTileState}
          stateLabel={internetStateLabel}
          primaryLabel={v4t(locale, "easyHome.internetConfigure")}
          onPrimary={() => navigate("/easy/internet")}
        />
        <EasyTile
          icon="wifi"
          title={v4t(locale, "easyHome.wifiCard")}
          body={v4t(locale, "easyHome.wifiSub")}
          meta={v4t(locale, "easyHome.unknownValue")}
          state="muted"
          stateLabel={v4t(locale, "easyHome.details")}
          primaryLabel={v4t(locale, "easyHome.wifiConfigure")}
          onPrimary={() => navigate("/easy/networks")}
        />
        <EasyTile
          icon="devices"
          title={v4t(locale, "easyHome.devicesCard")}
          body={v4t(locale, "easyHome.devicesSub")}
          meta={`${v4t(locale, "sys.cardInterfaces")} ${realInterfaces.length} · ${v4t(locale, "easy.withAddr")} ${realInterfaces.filter((i) => i.addresses.length > 0).length}`}
          state="muted"
          stateLabel={v4t(locale, "easyHome.details")}
          primaryLabel={v4t(locale, "easyHome.devicesOpen")}
          onPrimary={() => navigate("/easy/devices")}
        />
        <EasyTile
          icon="vpn"
          title={v4t(locale, "easyHome.vpnCard")}
          body={v4t(locale, "easyHome.vpnSub")}
          meta=""
          state="muted"
          stateLabel={v4t(locale, "easyHome.details")}
          primaryLabel={v4t(locale, "easyHome.vpnConfigure")}
          onPrimary={() => navigate("/easy/publish")}
        />
      </div>

      <div className="easy-tiles" style={{ gridTemplateColumns: "1fr" }}>
        <EasyTile
          icon="system"
          title={v4t(locale, "easyHome.systemCard")}
          body={v4t(locale, "easyHome.systemSub")}
          meta=""
          // Never claim "Healthy" on absence of findings alone — only
          // when we have actual freshness evidence from
          // /api/v1/overview AND verified system health. Otherwise
          // show muted / incomplete so the UI never lies about
          // verified health.
          state={systemTileState}
          stateLabel={systemStateLabel}
          primaryLabel={v4t(locale, "easyHome.systemOpen")}
          onPrimary={() => navigate("/easy/care")}
        />
      </div>

      <h2 className="v4-section-title">{v4t(locale, "easyHome.aboutTitle")}</h2>
      <dl className="easy-about">
        <div>
          <dt>{v4t(locale, "easyHome.aboutHostname")}</dt>
          <dd>{ov?.system.hostname ?? v4t(locale, "easyHome.unknownValue")}</dd>
        </div>
        <div>
          <dt>{v4t(locale, "easyHome.aboutUptime")}</dt>
          <dd>{formatUptime(ov?.system.uptimeSeconds ?? 0, locale)}</dd>
        </div>
        <div>
          <dt>{v4t(locale, "easyHome.aboutEnvironment")}</dt>
          <dd>{ov?.environment ?? v4t(locale, "easyHome.unknownValue")}</dd>
        </div>
        <div>
          <dt>{v4t(locale, "easyHome.aboutOs")}</dt>
          <dd>{ov?.system.os ?? v4t(locale, "easyHome.unknownValue")}</dd>
        </div>
        <div>
          <dt>{v4t(locale, "easyHome.aboutKernel")}</dt>
          <dd>{ov?.system.kernel ?? v4t(locale, "easyHome.unknownValue")}</dd>
        </div>
        <div>
          <dt>{v4t(locale, "easyHome.aboutArchitecture")}</dt>
          <dd>
            {ov?.system.architecture ?? v4t(locale, "easyHome.unknownValue")}
          </dd>
        </div>
      </dl>
    </div>
  );
}

function EasyTile(props: {
  icon: string;
  title: string;
  body: string;
  meta?: string;
  state: "good" | "warn" | "bad" | "muted";
  stateLabel: string;
  primaryLabel: string;
  onPrimary: () => void;
}) {
  return (
    <div className="easy-tile" data-tone={props.state}>
      <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
        <Icon name={props.icon} size={20} />
        <h3>{props.title}</h3>
      </div>
      <p
        style={{
          margin: 0,
          color: "var(--text-muted)",
          fontSize: "var(--fs-s)",
        }}
      >
        {props.body}
      </p>
      {props.meta && (
        <div className="tile-meta" style={{ color: "var(--text)" }}>
          {props.meta}
        </div>
      )}
      <div className="tile-state">{props.stateLabel}</div>
      <div className="tile-actions">
        <button type="button" onClick={props.onPrimary}>
          {props.primaryLabel} →
        </button>
      </div>
    </div>
  );
}

function formatUptime(seconds: number, locale: Locale): string {
  if (!Number.isFinite(seconds) || seconds <= 0)
    return v4t(locale, "easyHome.unknownValue");
  const total = Math.floor(seconds);
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const mins = Math.floor((total % 3600) / 60);
  if (days > 0) return v4t(locale, "sys.uptimeDaysHours", days, hours);
  if (hours > 0) return v4t(locale, "sys.uptimeHours", hours);
  return v4t(locale, "sys.uptimeMinutes", mins);
}

/* — Easy Internet — */

export function EasyInternetPage({
  navigate,
  client,
  bundle: _bundle,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (route: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const overview = useOverview(client);
  // Honest tri-state: a null result is a fetch still in flight (or
  // failed without a verdict) — never "empty". The "No uplinks" empty
  // state is reserved for a resolved observation that shows no WAN
  // interfaces (loading ≠ empty, P095).
  const overviewLoading = overview === null;
  const ov = overview?.ok ? overview.data : null;
  const defaultRoute = (ov?.routes ?? []).find((r) =>
    ["default", "0.0.0.0/0", "::/0"].includes(r.destination),
  );
  const gateway = defaultRoute?.gateway ?? "";
  const interfaces = (ov?.interfaces ?? []).filter(
    (i) => i.name?.startsWith("wan") || i.name === defaultRoute?.device,
  );
  const dns = ov?.dns?.nameservers ?? [];

  return (
    <div className="v4-page">
      <h1 className="v4-page-title">{v4t(locale, "easyHome.internetCard")}</h1>
      <p className="v4-page-subtitle">{v4t(locale, "easyHome.internetSub")}</p>
      <div className="v4-page-meta">
        <span className="v4-pill" data-kind="muted">
          {ov ? v4t(locale, "easy.uplinks") : "—"}
        </span>
        <span>
          {v4t(locale, "sys.cardInterfaces")} {interfaces.length}
        </span>
      </div>

      <div className="v4-grid-2">
        <article className="v4-card">
          <div className="v4-card-head">
            <span className="v4-card-icon">
              <Icon name="router" size={18} />
            </span>
            <h3>{v4t(locale, "easy.gateway")}</h3>
          </div>
          <div
            className="v4-mono"
            style={{ fontSize: "var(--fs-l)", color: "var(--text-strong)" }}
          >
            {gateway || v4t(locale, "easyHome.unknownValue")}
          </div>
          <div
            style={{
              marginTop: 8,
              fontSize: "var(--fs-s)",
              color: "var(--text-muted)",
            }}
          >
            {v4t(locale, "easy.defaultVia")} {defaultRoute?.device || "—"}
          </div>
        </article>
        <article className="v4-card">
          <div className="v4-card-head">
            <span className="v4-card-icon">
              <Icon name="dns" size={18} />
            </span>
            <h3>DNS</h3>
          </div>
          <ul style={{ margin: 0, padding: 0, listStyle: "none" }}>
            {dns.length === 0 && (
              <li style={{ color: "var(--text-muted)" }}>
                {v4t(locale, "easyHome.unknownValue")}
              </li>
            )}
            {dns.map((d) => (
              <li key={d} className="v4-mono" style={{ padding: "4px 0" }}>
                {d}
              </li>
            ))}
          </ul>
        </article>
      </div>

      <h2 className="v4-section-title">{v4t(locale, "easy.uplinks")}</h2>
      {overviewLoading ? (
        <EmptyState
          icon="internet"
          title={v4t(locale, "easy.readNet")}
          body={v4t(locale, "easy.readInfo")}
        />
      ) : !overview?.ok ? (
        <EmptyState
          icon="internet"
          title={v4t(locale, "easy.noRouter")}
          body={v4t(locale, "easy.unread")}
          action={v4t(locale, "easy.full")}
          onAction={() => navigate("/wan/connections")}
        />
      ) : interfaces.length === 0 ? (
        <EmptyState
          icon="internet"
          title={v4t(locale, "easy.noWan")}
          body={v4t(locale, "easy.wanInfo")}
          action={v4t(locale, "easy.full")}
          onAction={() => navigate("/wan/connections")}
        />
      ) : (
        <table className="v4-table">
          <thead>
            <tr>
              <th>{v4t(locale, "easy.interface")}</th>
              <th>{v4t(locale, "easy.address")}</th>
              <th>{v4t(locale, "easy.state")}</th>
            </tr>
          </thead>
          <tbody>
            {interfaces.map((i) => (
              <tr key={i.name}>
                <td style={{ fontWeight: 500 }}>{i.name}</td>
                <td className="v4-mono">
                  {i.addresses.length
                    ? i.addresses
                        .map((a) => `${a.address}/${a.prefixLength}`)
                        .join(", ")
                    : "—"}
                </td>
                <td>
                  <span
                    className="v4-status-pill"
                    data-tone={i.state === "up" ? "good" : "bad"}
                  >
                    {i.state === "up"
                      ? v4t(locale, "easy.up")
                      : i.state === "down"
                        ? v4t(locale, "easy.down")
                        : i.state}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

/* — Easy Networks (Wi-Fi + LAN) — */

export function EasyNetworksPage({
  navigate,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (route: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const overview = useOverview(client);
  // Loading ≠ empty (P096): a fetch still in flight or failed without a
  // verdict is never rendered as "no networks".
  const overviewLoading = overview === null;
  const ov = overview?.ok ? overview.data : null;
  const lanIfaces = (ov?.interfaces ?? []).filter(
    (i) => i.name?.startsWith("lan") || i.name?.startsWith("wlan"),
  );
  return (
    <div className="v4-page">
      <h1 className="v4-page-title">{v4t(locale, "easy.networks")}</h1>
      <p className="v4-page-subtitle">{v4t(locale, "easyHome.wifiSub")}</p>
      {overviewLoading ? (
        <EmptyState
          icon="wifi"
          title={v4t(locale, "easy.readNet")}
          body={v4t(locale, "easy.readInfo")}
        />
      ) : !overview?.ok ? (
        <EmptyState
          icon="wifi"
          title={v4t(locale, "easy.noRouter")}
          body={v4t(locale, "easy.unread")}
          action={v4t(locale, "easy.full")}
          onAction={() => navigate("/lan/wifi")}
        />
      ) : lanIfaces.length === 0 ? (
        <EmptyState
          icon="wifi"
          title={v4t(locale, "easy.wifiMissing")}
          body={v4t(locale, "easy.wifiInfo")}
          action={v4t(locale, "easy.full")}
          onAction={() => navigate("/lan/wifi")}
        />
      ) : (
        <table className="v4-table">
          <thead>
            <tr>
              <th>{v4t(locale, "easy.interface")}</th>
              <th>{v4t(locale, "easy.address")}</th>
              <th>{v4t(locale, "easy.state")}</th>
            </tr>
          </thead>
          <tbody>
            {lanIfaces.map((i) => (
              <tr key={i.name}>
                <td style={{ fontWeight: 500 }}>{i.name}</td>
                <td className="v4-mono">{i.addresses[0]?.address ?? "—"}</td>
                <td>
                  <span
                    className="v4-status-pill"
                    data-tone={i.state === "up" ? "good" : "bad"}
                  >
                    {i.state === "up"
                      ? v4t(locale, "easy.up")
                      : i.state === "down"
                        ? v4t(locale, "easy.down")
                        : i.state}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

/* — Easy Devices — */

export function EasyDevicesPage({
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (r: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const overview = useOverview(client);
  const ov = overview?.ok ? overview.data : null;
  // Easy Mode hides the loopback interface. Full Mode still
  // exposes it. The exclusion is local because loopback is
  // not a real device the operator needs to act on.
  const interfaces = ov?.interfaces ?? [];
  const realInterfaces = interfaces.filter((i) => i.name !== "lo");
  return (
    <div className="v4-page">
      <h1 className="v4-page-title">{v4t(locale, "easyHome.devicesCard")}</h1>
      <p className="v4-page-subtitle">{v4t(locale, "easyHome.devicesSub")}</p>
      <div className="v4-page-meta">
        <span className="v4-pill" data-kind="muted">
          {locale === "en"
            ? `${realInterfaces.length} interfaces`
            : `${v4t(locale, "sys.cardInterfaces")} ${realInterfaces.length}`}
        </span>
        <span>
          {v4t(locale, "easy.withAddr")}{" "}
          {realInterfaces.filter((i) => i.addresses.length > 0).length}
        </span>
      </div>
      <table className="v4-table">
        <thead>
          <tr>
            <th>{v4t(locale, "easy.interface")}</th>
            <th>{v4t(locale, "easy.address")}</th>
            <th>{v4t(locale, "easy.state")}</th>
          </tr>
        </thead>
        <tbody>
          {realInterfaces.map((i) => (
            <tr key={i.name}>
              <td style={{ fontWeight: 500 }}>{i.name}</td>
              <td className="v4-mono">{i.addresses[0]?.address ?? "—"}</td>
              <td>
                <span
                  className="v4-status-pill"
                  data-tone={i.state === "up" ? "good" : "bad"}
                >
                  {i.state === "up"
                    ? v4t(locale, "easy.up")
                    : i.state === "down"
                      ? v4t(locale, "easy.down")
                      : i.state}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/* — Easy Publish — */

// The installed catalogs contain native rows (id/name), while projection
// endpoints can supply ref.id/displayName. Keep only the display fields.
// A failed or malformed read must not be shown as an empty catalog.
function publishRows(result: FetchResult<unknown> | null) {
  if (!result?.ok || !Array.isArray(result.data)) return null;
  const rows: { id: string; name: string }[] = [];
  for (const entry of result.data) {
    if (!entry || typeof entry !== "object") return null;
    const id = entry.id ?? entry.ref?.id;
    const name = entry.name || entry.displayName || entry.interface;
    if (typeof id !== "string" || !id || typeof name !== "string" || !name)
      return null;
    rows.push({ id, name });
  }
  return rows;
}

export function EasyPublishPage({
  client,
  navigate,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (r: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const [wg, setWg] = useState<FetchResult<WireguardServerView[]> | null>(null);
  const [xray, setXray] = useState<FetchResult<XrayServerView[]> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchWireguardServers({ signal: ctl.signal }).then((r) => {
      if (!ctl.signal.aborted) setWg(r);
    });
    client.fetchXrayServers({ signal: ctl.signal }).then((r) => {
      if (!ctl.signal.aborted) setXray(r);
    });
    return () => ctl.abort();
  }, [client]);
  const cards = [
    {
      title: "WireGuard",
      icon: "vpn",
      path: "/tunnels/wireguard",
      kind: "vpn",
      result: wg,
    },
    {
      title: "Xray",
      icon: "tunnel",
      path: "/tunnels/xray",
      kind: "xray",
      result: xray,
    },
  ] as const;
  return (
    <div className="v4-page">
      <h1 className="v4-page-title">{v4t(locale, "easy.publish")}</h1>
      <p className="v4-page-subtitle">{v4t(locale, "easy.publishSub")}</p>
      <div className="v4-grid-2">
        {cards.map(({ title, icon, path, kind, result }) => {
          const rows = publishRows(result);
          return (
            <article className="v4-card" key={path}>
              <div className="v4-card-head">
                <span className="v4-card-icon">
                  <Icon name={icon} size={18} />
                </span>
                <h3>{title}</h3>
              </div>
              {result === null ? (
                <p role="status">{v4t(locale, "easy.readCatalog")}</p>
              ) : !rows ? (
                <p role="status">{v4t(locale, "easy.catalogError")}</p>
              ) : rows.length === 0 ? (
                <EmptyState
                  icon={icon}
                  title={v4t(locale, `empty.${kind}.title`)}
                  body={v4t(locale, `empty.${kind}.body`)}
                />
              ) : (
                <ul>
                  {rows.map((row) => (
                    <li key={row.id}>{row.name}</li>
                  ))}
                </ul>
              )}
              <button
                type="button"
                className="v4-btn"
                onClick={() => navigate(path)}
              >
                {v4t(locale, "easy.open")} {title}
              </button>
            </article>
          );
        })}
      </div>
    </div>
  );
}

/* — Easy Care — */

export function EasyCarePage({
  navigate,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  navigate: (r: string) => void;
  client: APIClient;
}) {
  const locale = useLocale();
  const doctor = useDoctor(client);
  const health = useHealth(client);

  // Centralized health derivation. Doctor findings come from here
  // (null when Doctor failed) — we never auto-convert a Doctor
  // error to "no findings".
  const derived = deriveHealth({
    health: health ?? null,
    doctor: doctor ?? null,
    overview: null,
  });
  const doctorState = derived.doctor;
  // `findings` is `null` until Doctor has responded. We do NOT
  // substitute `[]` for `null` because `[]` semantically means
  // "Doctor reported zero findings" — that is only valid after a
  // successful Doctor response. Before that, the count line is
  // suppressed entirely (loading / error states do not show a
  // numeric count).
  const findings = derived.doctorFindings;
  // Loading != empty. Doctor findings may be [] ONLY after a
  // successful Doctor request that returned an empty findings
  // collection. Loading and error are distinct from empty:
  //   loading    — no fetch resolved yet; show a neutral state,
  //                do NOT claim "no current Doctor findings"
  //   error      — Doctor unreachable; show "Doctor unavailable"
  //   empty      — Doctor success + zero findings; show
  //                "No current Doctor findings"
  //   findings   — Doctor success + ≥1 finding; show the cards
  const doctorStatus: "loading" | "unavailable" | "empty" | "findings" =
    doctorState === "loading"
      ? "loading"
      : doctorState === "error"
        ? "unavailable"
        : findings && findings.length > 0
          ? "findings"
          : "empty";
  const healthReachable = derived.api === "reachable";
  return (
    <div className="v4-page">
      <h1 className="v4-page-title">{v4t(locale, "easyCare.title")}</h1>
      <p className="v4-page-subtitle">{v4t(locale, "easyCare.subtitle")}</p>
      <div className="v4-page-meta">
        <span
          className="v4-pill"
          data-kind={healthReachable ? undefined : "warn"}
        >
          {healthReachable
            ? v4t(locale, "easyCare.apiReachable")
            : v4t(locale, "easyCare.apiUnreachable")}
        </span>
        {/* Numeric count is only rendered when Doctor has
            successfully responded. Loading / error states
            intentionally omit the count line so they can never
            be confused with "0 findings". */}
        {findings !== null && (
          <span>
            {findings.length} {v4t(locale, "easyCare.findingsCount")}
          </span>
        )}
      </div>

      {doctorStatus === "loading" ? (
        <EmptyState
          icon="doctor"
          title={v4t(locale, "easyCare.doctorLoadingTitle")}
          body={v4t(locale, "easyCare.doctorLoadingBody")}
        />
      ) : doctorStatus === "unavailable" ? (
        <EmptyState
          icon="doctor"
          title={v4t(locale, "easyCare.doctorUnavailableTitle")}
          body={v4t(locale, "easyCare.doctorUnavailableBody")}
          action={v4t(locale, "easyCare.doctorUnavailableAction")}
          onAction={() => {
            // The page re-fetches on remount; the simplest "Retry"
            // is to navigate to the same route again.
            navigate("/easy/care");
          }}
        />
      ) : doctorStatus === "empty" ? (
        <EmptyState
          icon="doctor"
          title={v4t(locale, "easyCare.doctorEmptyTitle")}
          body={v4t(locale, "easyCare.doctorEmptyBody")}
          action={v4t(locale, "easyCare.doctorEmptyAction")}
          onAction={() => navigate("/diagnostics/doctor")}
        />
      ) : (
        <div className="v4-grid-2">
          {(findings ?? []).map((f, idx) => (
            <article
              key={`${f.component}-${f.code}-${idx}`}
              className="v4-card"
            >
              <div className="v4-card-head">
                <span className="v4-card-icon">
                  <Icon name="warn" size={18} />
                </span>
                <div>
                  <h3>
                    {f.component} · {f.code}
                  </h3>
                  <p style={{ margin: 0 }}>
                    {f.message ?? f.description ?? ""}
                  </p>
                </div>
              </div>
              <button
                type="button"
                style={{
                  border: "1px solid var(--accent)",
                  background: "transparent",
                  color: "var(--accent-ink)",
                  padding: "8px 14px",
                  borderRadius: "var(--radius-pill)",
                  fontWeight: 500,
                  cursor: "pointer",
                  fontFamily: "inherit",
                }}
                onClick={() => navigate("/diagnostics/doctor")}
              >
                {v4t(locale, "easyCare.findingOpenAction")} →
              </button>
            </article>
          ))}
        </div>
      )}

      {!healthReachable && (
        <p style={{ marginTop: "var(--space-l)", color: "var(--text-muted)" }}>
          {v4t(locale, "sys.dataStale")}
        </p>
      )}
    </div>
  );
}
