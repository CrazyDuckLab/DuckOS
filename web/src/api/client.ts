/**
 * DuckOS V1 — typed API client.
 *
 * Every endpoint listed in the backend's server.go is wrapped
 * here. Pages call typed functions; we never raw-fetch from a
 * page. If a contract is missing we return `{ ok: false, reason:
 * "missing" }` so pages render an "API contract gap" state
 * instead of fake success.
 *
 * Mutation endpoints ALWAYS go through the Safe Apply workflow
 * (config/diff → config/apply → config/confirm/rollback). The
 * dashboard never invokes a low-level implementation API on a
 * mutable system.
 */
import type { Locale } from "../i18n/messages";
import type {
  Collection,
  ConfigApplyResponse,
  ConfigConfirmResponse,
  ConfigDiffResponse,
  ConfigIntent,
  ConfigRollbackResponse,
  ConfigStatus,
  DoctorFinding,
  SupportedObjectKind,
  TopologyEdge,
  TopologyNode,
  UplinkStatus,
  WireguardPeerView,
  WireguardServerView,
  XrayGroupView,
  XrayNodeView,
  XrayServerView,
  XrayUserView,
} from "./types";
import type { HealthTone, HealthSummary, TimeTrust } from "../state/store";

export type { ConfigStatus };
export type { ConfigIntent };
import type { Overview } from "../../../shared/api/types";

export class APIError extends Error {
  constructor(
    public readonly status: number,
    public readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}

export type FetchResult<T> =
  | { ok: true; data: T; age: number }
  | {
      ok: false;
      reason: "missing" | "unauthorized" | "forbidden" | "failed" | "network";
      message: string;
      status?: number;
    };

export interface FetchOptions {
  signal?: AbortSignal;
  method?: "GET" | "POST" | "PUT" | "DELETE";
  body?: unknown;
  fallbackToMissing?: boolean;
  /** Pass revision preconditions for conditional mutation. */
  revision?: string;
  /** Extra request headers (the migrate surface carries source
   * provenance this way). */
  headers?: Record<string, string>;
}

interface APIClientConfig {
  token: string;
  locale: Locale;
  onFetch?: (path: string, outcome: "ok" | "fail") => void;
}

export class APIClient {
  constructor(private config: APIClientConfig) {}

  setToken(token: string) {
    this.config.token = token;
  }
  setLocale(locale: Locale) {
    this.config.locale = locale;
  }
  token() {
    return this.config.token;
  }

  /**
   * The full set of public endpoints exposed by the V1 API.
   * Pages use the typed wrappers below; this constant is the
   * source of truth for what we know about.
   */
  static readonly ENDPOINTS = {
    authStatus: "/api/v1/auth/status",
    authLogin: "/api/v1/auth/login",
    authLogout: "/api/v1/auth/logout",
    authMe: "/api/v1/auth/me",
    authSessions: "/api/v1/auth/sessions",
    authUsers: "/api/v1/auth/users",
    authAudit: "/api/v1/auth/audit",
    authEnroll: "/api/v1/auth/enroll",

    overview: "/api/v1/overview",
    health: "/api/v1/health",
    ready: "/api/v1/ready",
    readiness: "/api/v1/readiness",
    doctor: "/api/v1/doctor",
    topology: "/api/v1/topology",
    multiwan: "/api/v1/multiwan",
    multiwanTopology: "/api/v1/multiwan/topology",
    capabilities: "/api/v1/capabilities",
    watchdog: "/api/v1/watchdog",
    sdwan: "/api/v1/sdwan",
    ddns: "/api/v1/ddns",
    linkfacts: "/api/v1/linkfacts",
    linktools: "/api/v1/linktools",
    portSecurity: "/api/v1/port-security",
    conntrack: "/api/v1/conntrack",
    explain: "/api/v1/explain",
    time: "/api/v1/time",
    apiSurface: "/api/v1/api-surface",
    diagjobs: "/api/v1/diagjobs",
    diagjobsRun: "/api/v1/diagjobs/run",
    nettoolsRun: "/api/v1/nettools/run",
    webhooks: "/api/v1/webhooks",
    radius: "/api/v1/radius",
    intca: "/api/v1/intca",
    acme: "/api/v1/acme",
    nat66: "/api/v1/nat66",
    externalTunnels: "/api/v1/external-tunnels",
    acceptance: "/api/v1/acceptance",
    watchdogSafeModeExit: "/api/v1/watchdog/safe-mode/exit",
    history: "/api/v1/history",
    portal: "/api/v1/portal",
    hotel: "/api/v1/hotel",
    modems: "/api/v1/modems",
    qos: "/api/v1/qos",
    qosPlan: "/api/v1/qos/plan",
    qosApply: "/api/v1/qos/apply",
    qosRollback: "/api/v1/qos/rollback",
    qosConfirm: "/api/v1/qos/confirm",
    ups: "/api/v1/ups",
    upsProbe: "/api/v1/ups/probe",
    migrate: "/api/v1/migrate",
    sites: "/api/v1/sites",
    wifi: "/api/v1/wifi",
    wifiTopology: "/api/v1/wifi/topology",
    wifiApply: "/api/v1/wifi/apply",
    wifiConfirm: "/api/v1/wifi/confirm",
    wifiRollback: "/api/v1/wifi/rollback",
    cellularConfirm: "/api/v1/cellular/confirm",
    cellularRollback: "/api/v1/cellular/rollback",
    cellular: "/api/v1/cellular",
    cellularPlan: "/api/v1/cellular/plan",
    cellularConnect: "/api/v1/cellular/connect",
    cellularDisconnect: "/api/v1/cellular/disconnect",
    cellularSimPin: "/api/v1/cellular/sim/pin",
    cellularSimPuk: "/api/v1/cellular/sim/puk",
    upgrade: "/api/v1/upgrade",
    upgradeStage: "/api/v1/upgrade/stage",
    upgradeActivate: "/api/v1/upgrade/activate",
    upgradeRollback: "/api/v1/upgrade/rollback",
    backup: "/api/v1/backup",
    backupDownload: "/api/v1/backup/download",
    backupRestore: "/api/v1/backup/restore",

    frr: "/api/v1/frr",
    dhcpSnoop: "/api/v1/dhcp-snoop",
    ipv6pd: "/api/v1/ipv6pd",
    dhcpSnoopApply: "/api/v1/dhcp-snoop/apply",
    frrApply: "/api/v1/frr/apply",
    frrConfirm: "/api/v1/frr/confirm",
    frrRollback: "/api/v1/frr/rollback",

    wireguard: "/api/v1/wireguard",
    wireguardPeers: "/api/v1/wireguard/peers",
    xray: "/api/v1/xray",
    xrayUsers: "/api/v1/xray/users",

    networkPreview: "/api/v1/network/preview",
    networkSimulate: "/api/v1/network/simulate",

    objects: "/api/v1/objects",

    config: "/api/v1/config",
    configStatus: "/api/v1/config/status",
    configDiff: "/api/v1/config/diff",
    configApply: "/api/v1/config/apply",
    configConfirm: "/api/v1/config/confirm",
    configRollback: "/api/v1/config/rollback",

    clientsExport: "/api/v1/clients/export",
    ztpIssue: "/api/v1/ztp/issue",
    ztpRedeem: "/api/v1/ztp/redeem",
  } as const;

  /** Generic typed fetch. */
  async fetch<T>(
    path: string,
    expectedSchemaVersion: string | null,
    options: FetchOptions = {},
  ): Promise<FetchResult<T>> {
    const startedAt = Date.now();
    const headers: Record<string, string> = {
      Accept: "application/json",
      Authorization: `Bearer ${this.config.token}`,
      "Accept-Language": this.config.locale,
    };
    let body: BodyInit | undefined;
    if (options.body !== undefined) {
      headers["Content-Type"] = "application/json";
      body = JSON.stringify(options.body);
    }
    if (options.revision) {
      headers["If-Match"] = options.revision;
    }
    for (const [k, v] of Object.entries(options.headers ?? {})) {
      headers[k] = v;
    }
    try {
      const response = await fetch(path, {
        method: options.method ?? "GET",
        headers,
        cache: "no-store",
        credentials: "omit",
        signal: options.signal ?? null,
        body,
      });
      if (response.status === 401) {
        this.config.onFetch?.(path, "fail");
        return {
          ok: false,
          reason: "unauthorized",
          message:
            "Access was denied. Check your administrator token and reconnect.",
          status: 401,
        };
      }
      if (response.status === 403) {
        this.config.onFetch?.(path, "fail");
        return {
          ok: false,
          reason: "forbidden",
          message: "You do not have permission for this view.",
          status: 403,
        };
      }
      if (response.status === 404 && options.fallbackToMissing) {
        this.config.onFetch?.(path, "fail");
        return {
          ok: false,
          reason: "missing",
          message: `No contract yet for ${path}.`,
          status: 404,
        };
      }
      if (!response.ok) {
        this.config.onFetch?.(path, "fail");
        // Product language first — the technical evidence (HTTP code +
        // path) is preserved in the returned `status` and travels with
        // the FetchResult so callers can surface it under "Technical
        // details" instead of in the headline.
        let message =
          response.status === 400
            ? "DuckOS could not verify the current system state. Try again before applying network changes."
            : response.status === 401
              ? "Your session is no longer valid. Reconnect to continue."
              : response.status === 403
                ? "You don't have permission for this view."
                : response.status === 404
                  ? "This page is not available on this installation."
                  : response.status === 503
                    ? "A DuckOS service is unavailable right now. Try again, or open diagnostics."
                    : "DuckOS couldn't reach the network at the moment. Try again, or open diagnostics.";
        try {
          const text = await response.text();
          if (text.length > 0) {
            const parsed = JSON.parse(text) as {
              code?: string;
              detail?: string;
              error?: { message?: string };
            };
            // Prefer the backend's detail when it gives actionable text.
            if (
              parsed.detail &&
              parsed.detail.length > 0 &&
              parsed.detail.length < 200
            ) {
              message = parsed.detail;
            } else if (
              parsed.error?.message &&
              parsed.error.message.length > 0 &&
              parsed.error.message.length < 200
            ) {
              // Canonical API problem documents nest the reason under
              // error.message; surfacing it keeps refusals honest.
              message = parsed.error.message;
            }
          }
        } catch {
          // ignore — fall back to generic message
        }
        return {
          ok: false,
          reason: "failed",
          message,
          status: response.status,
        };
      }
      const text = await response.text();
      const parsed: unknown = text.length === 0 ? null : JSON.parse(text);
      if (
        expectedSchemaVersion !== null &&
        typeof parsed === "object" &&
        parsed !== null &&
        (parsed as { schemaVersion?: unknown }).schemaVersion !==
          expectedSchemaVersion
      ) {
        this.config.onFetch?.(path, "fail");
        return {
          ok: false,
          reason: "failed",
          message:
            "This API schema is not supported by the installed dashboard.",
        };
      }
      this.config.onFetch?.(path, "ok");
      return { ok: true, data: parsed as T, age: Date.now() - startedAt };
    } catch (err) {
      this.config.onFetch?.(path, "fail");
      return {
        ok: false,
        reason: "network",
        message:
          err instanceof Error
            ? `The API at ${path} did not respond. (${err.message})`
            : `The API at ${path} did not respond.`,
      };
    }
  }

  /* — Overview / health — */
  fetchOverview(options: FetchOptions = {}) {
    return this.fetch<Overview>(APIClient.ENDPOINTS.overview, "1", options);
  }
  fetchHealth(options: FetchOptions = {}) {
    return this.fetch<HealthPayload>(APIClient.ENDPOINTS.health, null, options);
  }
  fetchReady(options: FetchOptions = {}) {
    return this.fetch<{
      status: string;
      buildVersion?: string;
      buildCommit?: string;
    }>(APIClient.ENDPOINTS.ready, null, options);
  }
  fetchReadiness(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.readiness, null, options);
  }
  fetchDoctor(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.doctor, null, options);
  }
  fetchTopology(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.topology, null, options);
  }
  fetchMultiwan(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.multiwan, null, options);
  }
  fetchCapabilities(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.capabilities, null, options);
  }
  explainPath(src: string, dst: string, options: FetchOptions = {}) {
    const qs = new URLSearchParams({ src, dst });
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.explain}?${qs.toString()}`,
      null,
      options,
    );
  }
  fetchDiagJobs(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.diagjobs, null, options);
  }
  runDiagJob(kind: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.diagjobsRun, null, {
      ...options,
      method: "POST",
      body: { kind },
    });
  }
  runAcceptance(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.acceptance + "/run", null, {
      ...options,
      method: "POST",
      body: {},
    });
  }
  fetchAcceptance(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.acceptance, null, options);
  }
  fetchExternalTunnels(options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.externalTunnels,
      null,
      options,
    );
  }
  fetchNat66(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.nat66, null, options);
  }
  fetchAcme(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.acme, null, options);
  }
  putAcmeRenewal(r: Record<string, unknown>, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.acme, null, {
      ...options,
      method: "PUT",
      body: r,
    });
  }
  fetchIntCA(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.intca, null, options);
  }
  putIntCACertificateAuthority(
    ca: Record<string, unknown>,
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.intca + "/cas", null, {
      ...options,
      method: "PUT",
      body: ca,
    });
  }
  revokeIntCACertificate(serial: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.intca + "/revoke", null, {
      ...options,
      method: "POST",
      body: { serial },
    });
  }
  fetchRadius(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.radius, null, options);
  }
  putRadius(server: Record<string, unknown>, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.radius, null, {
      ...options,
      method: "PUT",
      body: server,
    });
  }
  fetchWebhooks(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.webhooks, null, options);
  }
  putWebhook(w: Record<string, unknown>, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.webhooks, null, {
      ...options,
      method: "PUT",
      body: w,
    });
  }
  deleteWebhook(id: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.webhooks}/${encodeURIComponent(id)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  runNetTool(tool: string, target: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.nettoolsRun, null, {
      ...options,
      method: "POST",
      body: { tool, target },
    });
  }
  fetchApiSurface(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.apiSurface, null, options);
  }
  fetchTime(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.time, null, options);
  }
  applyTimeConfig(
    cfg: { timezone: string; ntp: boolean; servers: string[] },
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.time + "/config", null, {
      ...options,
      method: "PUT",
      body: cfg,
    });
  }
  fetchConntrack(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.conntrack, null, options);
  }
  fetchLinkTools(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.linktools, null, options);
  }
  fetchLinkFacts(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.linkfacts, null, options);
  }
  fetchPortSecurity(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.portSecurity, null, options);
  }
  putPortSecurityEntry(
    entry: Record<string, unknown>,
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.portSecurity, null, {
      ...options,
      method: "PUT",
      body: entry,
    });
  }
  deletePortSecurityEntry(port: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.portSecurity + "/" + encodeURIComponent(port),
      null,
      { ...options, method: "DELETE" },
    );
  }
  applyPortSecurity(options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.portSecurity + "/apply",
      null,
      {
        ...options,
        method: "POST",
        body: {},
      },
    );
  }
  fetchDdns(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ddns, null, options);
  }
  putDdnsRecord(record: Record<string, unknown>, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ddns + "/records", null, {
      ...options,
      method: "PUT",
      body: record,
    });
  }
  runDdnsUpdate(id: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ddns + "/update", null, {
      ...options,
      method: "POST",
      body: { id },
    });
  }
  deleteDdnsRecord(id: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.ddns + "/records/" + encodeURIComponent(id),
      null,
      { ...options, method: "DELETE" },
    );
  }
  fetchSdwan(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.sdwan, null, options);
  }
  fetchWatchdog(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.watchdog, null, options);
  }
  exitWatchdogSafeMode(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.watchdogSafeModeExit, null, {
      ...options,
      method: "POST",
    });
  }
  fetchHistory(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.history, null, options);
  }
  fetchDhcpLeases(options: FetchOptions = {}) {
    return this.fetch<unknown>("/api/v1/dhcp/leases", null, options);
  }
  fetchPortal(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.portal, null, options);
  }
  updatePortalConfig(config: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.portal + "/config", null, {
      ...options,
      method: "PUT",
      body: config,
    });
  }
  authorizePortalSession(ip: string, mac?: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.portal + "/sessions", null, {
      ...options,
      method: "POST",
      body: { ip, mac },
    });
  }
  revokePortalSession(ip: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.portal + "/sessions/" + encodeURIComponent(ip),
      null,
      { ...options, method: "DELETE" },
    );
  }
  fetchHotelRooms(options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.hotel + "/rooms",
      null,
      options,
    );
  }
  upsertHotelRoom(room: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.hotel + "/rooms", null, {
      ...options,
      method: "PUT",
      body: room,
    });
  }
  removeHotelRoom(id: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.hotel + "/rooms/" + encodeURIComponent(id),
      null,
      { ...options, method: "DELETE" },
    );
  }
  fetchModems(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.modems, null, options);
  }
  updateMultiWanTopology(topology: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.multiwanTopology, null, {
      ...options,
      method: "PUT",
      body: { version: 1, topology },
    });
  }
  fetchSites(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.sites, null, options);
  }
  fetchWifi(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.wifi, null, options);
  }

  putWifiTopology(plan: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.wifiTopology, null, {
      ...options,
      method: "PUT",
      body: plan,
    });
  }

  applyWifi(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.wifiApply, null, {
      ...options,
      method: "POST",
    });
  }

  confirmWifiTx(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.wifiConfirm, null, {
      ...options,
      method: "POST",
      body: { transactionId },
    });
  }

  rollbackWifiTx(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.wifiRollback, null, {
      ...options,
      method: "POST",
      body: { transactionId },
    });
  }

  fetchCellular(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellular, null, options);
  }

  fetchCellularPlan(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularPlan, null, options);
  }

  putCellularPlan(plan: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularPlan, null, {
      ...options,
      method: "PUT",
      body: plan,
    });
  }

  connectCellular(profile = "", options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularConnect, null, {
      ...options,
      method: "POST",
      body: { profile },
    });
  }

  disconnectCellular(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularDisconnect, null, {
      ...options,
      method: "POST",
    });
  }

  /** SIM PIN unlock — the PIN rides the request body only. */
  unlockSimPin(pin: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularSimPin, null, {
      ...options,
      method: "POST",
      body: { pin },
    });
  }

  /** SIM PUK unlock with the replacement PIN — body only. */
  unlockSimPuk(puk: string, newPin: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularSimPuk, null, {
      ...options,
      method: "POST",
      body: { puk, newPin },
    });
  }

  confirmCellularTx(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularConfirm, null, {
      ...options,
      method: "POST",
      body: { transactionId },
    });
  }

  rollbackCellularTx(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.cellularRollback, null, {
      ...options,
      method: "POST",
      body: { transactionId },
    });
  }
  fetchQos(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.qos, null, options);
  }
  fetchUps(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ups, null, options);
  }
  fetchBackup(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.backup, null, options);
  }

  importBackupEnvelope(
    envelope: ArrayBuffer | Blob,
    options: FetchOptions = {},
  ) {
    return this.rawFetch("/api/v1/backup/import", envelope, options);
  }

  recoverFromBackup(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>("/api/v1/backup/recover", null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  createBackup(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.backup, null, {
      ...options,
      method: "POST",
      body: { reason: "operator export" },
    });
  }

  private async rawFetch(
    path: string,
    body: ArrayBuffer | Blob,
    options: FetchOptions,
  ) {
    const token = await this.token();
    const headers: Record<string, string> = {
      "Content-Type": "application/octet-stream",
    };
    if (token) headers.Authorization = `Bearer ${token}`;
    const res = await fetch(path, {
      method: "POST",
      headers,
      ...(options.signal ? { signal: options.signal } : {}),
      body: body as BodyInit,
    });
    let data: unknown = null;
    try {
      data = await res.json();
    } catch {
      data = null;
    }
    return {
      ok: res.ok,
      status: res.status,
      data,
      message: res.ok ? "" : `HTTP ${res.status}`,
    };
  }

  backupDownloadURL(id: string): string {
    return APIClient.ENDPOINTS.backupDownload + "?id=" + encodeURIComponent(id);
  }
  fetchUpgrade(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.upgrade, null, options);
  }
  fetchFrr(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.frr, null, options);
  }
  fetchWireguardServers(options: FetchOptions = {}) {
    return this.fetch<WireguardServerView[]>(
      `${APIClient.ENDPOINTS.wireguard}/servers`,
      null,
      options,
    );
  }
  fetchWireguardPeers(options: FetchOptions = {}) {
    return this.fetch<WireguardPeerView[]>(
      `${APIClient.ENDPOINTS.wireguard}/peers`,
      null,
      options,
    );
  }
  fetchXrayServers(options: FetchOptions = {}) {
    return this.fetch<XrayServerView[]>(
      `${APIClient.ENDPOINTS.xray}/servers`,
      null,
      options,
    );
  }
  fetchXrayUsers(serverId?: string, options: FetchOptions = {}) {
    const query = serverId ? `?server=${encodeURIComponent(serverId)}` : "";
    return this.fetch<XrayUserView[]>(
      `${APIClient.ENDPOINTS.xray}/users${query}`,
      null,
      options,
    );
  }
  fetchXraySubscriptions(options: FetchOptions = {}) {
    return this.fetch<unknown[]>(
      `${APIClient.ENDPOINTS.xray}/subscriptions`,
      null,
      options,
    );
  }
  createXraySubscription(
    sub: Record<string, unknown>,
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/subscriptions`,
      null,
      { ...options, method: "POST", body: sub },
    );
  }
  deleteXraySubscription(id: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/subscriptions/${encodeURIComponent(id)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  fetchAuthStatus(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.authStatus, null, options);
  }
  fetchAuthMe(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.authMe, null, options);
  }

  /* — Generic objects list — */
  fetchObjects(
    kind: SupportedObjectKind,
    params: { limit?: number; after?: string } = { limit: 100 },
    options: FetchOptions = {},
  ) {
    const qs = new URLSearchParams();
    if (params.limit) qs.set("limit", String(params.limit));
    if (params.after) qs.set("after", params.after);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return this.fetch<Collection>(
      `${APIClient.ENDPOINTS.objects}/${kind}${suffix}`,
      null,
      options,
    );
  }

  /* — Safe Apply / config transaction — */
  fetchConfigStatus(options: FetchOptions = {}) {
    return this.fetch<ConfigStatus>(
      APIClient.ENDPOINTS.configStatus,
      null,
      options,
    );
  }
  fetchConfig(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.config, null, options);
  }
  configDiff(intent: ConfigIntent, options: FetchOptions = {}) {
    return this.fetch<ConfigDiffResponse>(
      APIClient.ENDPOINTS.configDiff,
      null,
      { ...options, method: "POST", body: { desired: intent } },
    );
  }
  configApply(
    intent: ConfigIntent,
    opts?: {
      expected?: string;
      windowSeconds?: number;
      reason?: string;
      requestId?: string;
    },
    options: FetchOptions = {},
  ) {
    return this.fetch<ConfigApplyResponse>(
      APIClient.ENDPOINTS.configApply,
      null,
      {
        ...options,
        method: "POST",
        // Go engine.ConfigApplyRequest contract: requestId (the
        // client-created request identity — the backend stores it as
        // the transaction id), expected (optimistic concurrency on the
        // diff's baseRevision), windowSeconds and reason (the revision
        // journal mandates a non-empty reason). The desired-objects
        // composition happens API-side; the legacy
        // diffHash/confirmWindowSeconds keys were silently dropped by
        // the backend decoder.
        body: {
          desired: intent,
          requestId: opts?.requestId,
          expected: opts?.expected,
          windowSeconds: opts?.windowSeconds,
          reason: opts?.reason,
        },
      },
    );
  }
  configConfirm(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<ConfigConfirmResponse>(
      `${APIClient.ENDPOINTS.configConfirm}/${encodeURIComponent(transactionId)}`,
      null,
      { ...options, method: "POST" },
    );
  }
  configRollback(
    transactionId: string,
    reason?: string,
    options: FetchOptions = {},
  ) {
    return this.fetch<ConfigRollbackResponse>(
      `${APIClient.ENDPOINTS.configRollback}/${encodeURIComponent(transactionId)}`,
      null,
      { ...options, method: "POST", body: reason ? { reason } : {} },
    );
  }

  /* — Network planner — */
  networkPreview(desired: ConfigIntent, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.networkPreview, null, {
      ...options,
      method: "POST",
      body: { desired },
    });
  }
  networkSimulate(desired: ConfigIntent, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.networkSimulate, null, {
      ...options,
      method: "POST",
      body: { desired },
    });
  }

  /* — QoS / FRR apply — */
  qosApply(plan: unknown, options: FetchOptions = {}) {
    // The API decodes the body DIRECTLY into qos.Plan (DisallowUnknown
    // fields) — a {plan: ...} wrapper answers 400 (live witness: the
    // P067 generator's first live apply).
    return this.fetch<unknown>(APIClient.ENDPOINTS.qosApply, null, {
      ...options,
      method: "POST",
      body: plan,
    });
  }
  // The P067 plan generator preview (qos-design.md): a pure render
  // over the committed classes with the requested shaper — nothing is
  // applied until the operator POSTs the plan to qosApply.
  qosPlan(link: string, rateKbps: number, options: FetchOptions = {}) {
    const q = new URLSearchParams({
      link,
      rateKbps: String(rateKbps),
    });
    return this.fetch<unknown>(
      APIClient.ENDPOINTS.qosPlan + "?" + q.toString(),
      null,
      { ...options, method: "GET" },
    );
  }
  qosConfirm(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.qosConfirm, null, {
      method: "POST",
      ...options,
    });
  }
  qosRollback(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.qosRollback, null, {
      ...options,
      method: "POST",
    });
  }
  frrApply(plan: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.frrApply, null, {
      ...options,
      method: "POST",
      body: { plan },
    });
  }
  fetchIpv6pd(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ipv6pd, null, options);
  }
  ipv6pdWithdraw(options: FetchOptions = {}) {
    return this.fetch<unknown>(`${APIClient.ENDPOINTS.ipv6pd}/withdraw`, null, {
      ...options,
      method: "POST",
      body: {},
    });
  }
  fetchDhcpSnoop(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.dhcpSnoop, null, options);
  }
  putDhcpSnoop(cfg: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.dhcpSnoop, null, {
      ...options,
      method: "PUT",
      body: cfg,
    });
  }
  applyDhcpSnoop(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.dhcpSnoopApply, null, {
      ...options,
      method: "POST",
    });
  }
  frrConfirm(transactionId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.frrConfirm, null, {
      ...options,
      method: "POST",
      body: { id: transactionId },
    });
  }
  frrRollback(
    payload: { id?: string; reason?: string } = {},
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.frrRollback, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  /* — Upgrade lifecycle — */
  upgradeStage(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.upgradeStage, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }
  upgradeActivate(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.upgradeActivate, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }
  upgradeRollback(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.upgradeRollback, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  /* — Backup restore — */
  backupRestore(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.backupRestore, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  /* — UPS probe — */
  upsProbe(options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.upsProbe, null, {
      ...options,
      method: "POST",
    });
  }

  /* — Migration — */
  migrate(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.migrate, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  /* — ZTP — */
  ztpIssue(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ztpIssue, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }
  ztpRedeem(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.ztpRedeem, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }

  /* — WireGuard lifecycle — */
  wireguardServer(serverId: string, options: FetchOptions = {}) {
    return this.fetch<WireguardServerView>(
      `${APIClient.ENDPOINTS.wireguard}/servers/${encodeURIComponent(serverId)}`,
      null,
      options,
    );
  }
  wireguardCreateServer(server: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.wireguard}/servers`,
      null,
      { ...options, method: "POST", body: server },
    );
  }
  wireguardDeleteServer(serverId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.wireguard}/servers/${encodeURIComponent(serverId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  wireguardPeer(peerId: string, options: FetchOptions = {}) {
    return this.fetch<WireguardPeerView>(
      `${APIClient.ENDPOINTS.wireguard}/peers/${encodeURIComponent(peerId)}`,
      null,
      options,
    );
  }
  wireguardCreatePeer(peer: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(`${APIClient.ENDPOINTS.wireguard}/peers`, null, {
      ...options,
      method: "POST",
      body: peer,
    });
  }
  wireguardUpdatePeer(
    peerId: string,
    peer: unknown,
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.wireguard}/peers/${encodeURIComponent(peerId)}`,
      null,
      { ...options, method: "PUT", body: peer },
    );
  }
  wireguardDeletePeer(peerId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.wireguard}/peers/${encodeURIComponent(peerId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }

  /* — Xray lifecycle — */
  xrayCreateServer(server: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(`${APIClient.ENDPOINTS.xray}/servers`, null, {
      ...options,
      method: "POST",
      body: server,
    });
  }
  xrayDeleteServer(serverId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/servers/${encodeURIComponent(serverId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  xrayCreateUser(user: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(`${APIClient.ENDPOINTS.xray}/users`, null, {
      ...options,
      method: "POST",
      body: user,
    });
  }
  xrayDeleteUser(userId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/users/${encodeURIComponent(userId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  /* Xray Center: protocol/transport/security capability matrix
     (same matrix the Go compatibility engine enforces; mirrored
     client-side so invalid combinations are refused before POST). */
  static readonly XRAY_PROTOCOLS = [
    "vless",
    "vmess",
    "trojan",
    "shadowsocks",
    "socks",
    "http",
  ] as const;
  static readonly XRAY_TRANSPORTS = [
    "tcp",
    "ws",
    "grpc",
    "xhttp",
    "httpupgrade",
    "kcp",
  ] as const;
  static readonly XRAY_SECURITY = ["none", "tls", "reality"] as const;
  static xrayRealityAllowed(protocol: string, transport: string): boolean {
    return (
      protocol === "vless" && (transport === "tcp" || transport === "xhttp")
    );
  }
  static xrayFlowAllowed(
    protocol: string,
    transport: string,
    security: string,
  ): boolean {
    return (
      protocol === "vless" && transport === "tcp" && security === "reality"
    );
  }
  static readonly XRAY_SS_METHODS = [
    "aes-128-gcm",
    "aes-256-gcm",
    "chacha20-poly1305",
    "2022-blake3-aes-128-gcm",
    "2022-blake3-aes-256-gcm",
    "2022-blake3-chacha20-poly1305",
  ] as const;
  xrayUpdateServer(
    serverId: string,
    server: unknown,
    options: FetchOptions = {},
  ) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/servers/${encodeURIComponent(serverId)}`,
      null,
      { ...options, method: "PUT", body: server },
    );
  }
  xrayUpdateUser(userId: string, user: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/users/${encodeURIComponent(userId)}`,
      null,
      { ...options, method: "PUT", body: user },
    );
  }
  xrayDeleteProfile(profileId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/profiles/${encodeURIComponent(profileId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  xrayCreateSubscription(sub: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/subscriptions`,
      null,
      {
        ...options,
        method: "POST",
        body: sub,
      },
    );
  }
  /* — Nodes management (real center surface) — */
  fetchXrayNodes(options: FetchOptions = {}) {
    return this.fetch<XrayNodeView[]>(
      `${APIClient.ENDPOINTS.xray}/center/nodes`,
      null,
      options,
    );
  }
  fetchXrayGroups(options: FetchOptions = {}) {
    return this.fetch<XrayGroupView[]>(
      `${APIClient.ENDPOINTS.xray}/center/groups`,
      null,
      options,
    );
  }
  fetchXrayStorage(options: FetchOptions = {}) {
    return this.fetch<{ domains: Record<string, string> }>(
      `${APIClient.ENDPOINTS.xray}/center/storage`,
      null,
      options,
    );
  }
  xrayIssueEnrollToken(options: FetchOptions = {}) {
    return this.fetch<{ token: string }>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/enroll-token`,
      null,
      { ...options, method: "POST" },
    );
  }
  xrayStageRotation(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<{ credential: string; state: string }>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}/rotate`,
      null,
      { ...options, method: "POST" },
    );
  }
  fetchXrayRotationState(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<{ state: string }>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}/rotation`,
      null,
      options,
    );
  }
  xrayCancelRotation(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<{ state: string }>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}/rotate/cancel`,
      null,
      { ...options, method: "POST" },
    );
  }
  xraySuspendNode(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}/suspend`,
      null,
      { ...options, method: "POST" },
    );
  }
  xrayResumeNode(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}/resume`,
      null,
      { ...options, method: "POST" },
    );
  }
  xrayRevokeNode(nodeId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/center/nodes/${encodeURIComponent(nodeId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }
  xrayReconcileStorage(options: FetchOptions = {}) {
    return this.fetch<{ result: string }>(
      `${APIClient.ENDPOINTS.xray}/center/storage/reconcile`,
      null,
      { ...options, method: "POST" },
    );
  }
  fetchXrayCenterStats(options: FetchOptions = {}) {
    return this.fetch<{
      stale: boolean;
      collectedAt?: string;
      ledger?: Record<string, number>;
      note?: string;
    }>(`${APIClient.ENDPOINTS.xray}/center/stats`, null, options);
  }
  fetchXrayDiagnostics(subject: string, options: FetchOptions = {}) {
    return this.fetch<
      Array<{
        code: string;
        severity: string;
        summary: string;
        remediation: string;
        evidence?: string[];
      }>
    >(
      `${APIClient.ENDPOINTS.xray}/center/diagnostics?subject=${encodeURIComponent(subject)}`,
      null,
      options,
    );
  }
  xrayDeleteSubscription(subId: string, options: FetchOptions = {}) {
    return this.fetch<unknown>(
      `${APIClient.ENDPOINTS.xray}/subscriptions/${encodeURIComponent(subId)}`,
      null,
      { ...options, method: "DELETE" },
    );
  }

  /* — Clients export (admin-initiated, never in-app store) — */
  clientsExport(payload: unknown, options: FetchOptions = {}) {
    return this.fetch<unknown>(APIClient.ENDPOINTS.clientsExport, null, {
      ...options,
      method: "POST",
      body: payload,
    });
  }
}

/** Health payload — what `/api/v1/health` returns. Used by the System
 * Overview, Easy home, Easy care, and the inspector. Kept in sync with
 * the backend `HealthResponse` JSON shape.
 *
 * Production contract is intentionally minimal:
 *   { "status": "ok", "schemaVersion": "1" }
 *
 * Component-level health, time trust, and findings come from their own
 * dedicated endpoints (`/api/v1/overview`, `/api/v1/doctor`,
 * `/api/v1/topology`). The Easy Care page reads component state from
 * `useDoctor()` and never from this payload. */
export type HealthPayload = {
  status: "ok" | "degraded" | "unavailable" | string;
  schemaVersion: string;
};

export function toneFromResult(
  reason?: "missing" | "unauthorized" | "forbidden" | "failed" | "network",
): HealthTone {
  if (!reason) return "good";
  if (reason === "unauthorized" || reason === "forbidden") return "warn";
  return "bad";
}

export function inferTimeTrust(payload: unknown): TimeTrust {
  if (typeof payload !== "object" || payload === null) return "unknown";
  const p = payload as Record<string, unknown>;
  const t = p.timeTrust ?? p.clockTrusted ?? p.time ?? p.clock;
  if (t === "trusted" || t === true) return "trusted";
  if (t === "untrusted" || t === false) return "untrusted";
  return "unknown";
}

export function countFindings(payload: unknown): number {
  if (typeof payload !== "object" || payload === null) return 0;
  const p = payload as Record<string, unknown>;
  if (Array.isArray(p.findings)) return p.findings.length;
  if (Array.isArray(p.issues)) return p.issues.length;
  return 0;
}

export function countPending(payload: unknown): number {
  if (typeof payload !== "object" || payload === null) return 0;
  const p = payload as Record<string, unknown>;
  if (Array.isArray(p.pending)) return p.pending.length;
  if (Array.isArray(p.candidates)) return p.candidates.length;
  if (Array.isArray(p.changes)) return p.changes.length;
  return 0;
}

export function emptyHealth(): HealthSummary {
  return {
    overview: "unknown",
    readiness: "unknown",
    doctor: "unknown",
    topology: "unknown",
    reachable: false,
    lastObservedAt: null,
    timeTrust: "unknown",
    activeIncidents: 0,
    pendingChanges: 0,
  };
}

/** Internal helpers pages may use. */
export function asUplinks(payload: unknown): UplinkStatus[] {
  if (!payload || typeof payload !== "object") return [];
  const p = payload as {
    uplinks?: Array<Record<string, unknown>>;
    topology?: Array<Record<string, unknown>>;
  };
  const list = p.uplinks ?? p.topology ?? [];
  return list.map((u) => ({
    name: String(u.name ?? u.iface ?? u.interface ?? "—"),
    type: u.type ? String(u.type) : undefined,
    role: u.role ? String(u.role) : undefined,
    state: u.state ? String(u.state) : undefined,
    health: u.health ? String(u.health) : undefined,
    gateway: u.gateway ? String(u.gateway) : undefined,
    ipv4: u.ipv4 ? String(u.ipv4) : undefined,
    ipv6: u.ipv6 ? String(u.ipv6) : undefined,
    mtu: typeof u.mtu === "number" ? u.mtu : undefined,
  }));
}

export function asDoctorFindings(payload: unknown): DoctorFinding[] {
  if (Array.isArray(payload)) return payload as DoctorFinding[];
  if (!payload || typeof payload !== "object") return [];
  const p = payload as { findings?: unknown; issues?: unknown };
  const list = Array.isArray(p.findings)
    ? p.findings
    : Array.isArray(p.issues)
      ? p.issues
      : [];
  return list as DoctorFinding[];
}

export function asTopology(payload: unknown): {
  nodes: TopologyNode[];
  edges: TopologyEdge[];
} {
  if (!payload || typeof payload !== "object") return { nodes: [], edges: [] };
  const p = payload as { nodes?: unknown; edges?: unknown; links?: unknown };
  const nodes = (Array.isArray(p.nodes) ? p.nodes : []) as TopologyNode[];
  const edges = (
    Array.isArray(p.edges) ? p.edges : Array.isArray(p.links) ? p.links : []
  ) as TopologyEdge[];
  return { nodes, edges };
}
