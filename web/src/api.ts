import type { Overview } from "../../shared/api/types";

export class APIError extends Error {
  constructor(
    public readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "APIError";
  }
}

export async function fetchOverview(
  token: string,
  signal: AbortSignal,
): Promise<Overview> {
  const response = await fetch("/api/v1/overview", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    if (response.status === 401 || response.status === 403) {
      throw new APIError(
        response.status,
        "Access was denied. Check your administrator token and reconnect.",
      );
    }
    throw new APIError(
      response.status,
      `The system could not be observed (HTTP ${response.status}). Check the API and Agent services.`,
    );
  }
  const result: Overview = await response.json();
  if (result.schemaVersion !== "1")
    throw new Error(
      "This API schema is not supported by the installed dashboard.",
    );
  return result;
}

// Speed Lab API client. The mirror of internal/speedlab's
// Request / ActiveRef / Summary shapes.
export type SpeedLabKind = "latency" | "http" | "throughput";

export interface SpeedLabRequest {
  id?: string;
  kind: SpeedLabKind;
  target: {
    host?: string;
    port?: number;
    url?: string;
    label?: string;
  };
  duration: number; // milliseconds, since JSON has no Duration
  maxSamples?: number;
  operator?: string;
  reason?: string;
}

export interface SpeedLabActiveRef {
  id: string;
  state: "pending" | "running" | "done" | "failed";
  startedAt?: string;
}

export interface SpeedLabLatencyStats {
  count: number;
  minMicros: number;
  avgMicros: number;
  maxMicros: number;
  p50Micros: number;
  p95Micros: number;
  p99Micros: number;
}

export interface SpeedLabThroughStats {
  bytes: number;
  seconds: number;
  bytesPerSecond: number;
}

export interface SpeedLabSummary {
  id: string;
  kind: SpeedLabKind;
  target: SpeedLabRequest["target"];
  startedAt: string;
  finishedAt?: string;
  samples?: number;
  duration?: number;
  latency?: SpeedLabLatencyStats;
  throughput?: SpeedLabThroughStats;
  status: string;
  error?: string;
}

export async function startSpeedLabProbe(
  token: string,
  body: SpeedLabRequest,
  signal: AbortSignal,
): Promise<SpeedLabActiveRef> {
  const response = await fetch("/api/v1/speedlab/probes", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(body),
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Speed Lab probe start failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as SpeedLabActiveRef;
}

export async function listSpeedLabProbes(
  token: string,
  signal: AbortSignal,
): Promise<SpeedLabActiveRef[]> {
  const response = await fetch("/api/v1/speedlab/probes", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Speed Lab list failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as SpeedLabActiveRef[];
}

export async function getSpeedLabProbe(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<{ state: string; summary: SpeedLabSummary }> {
  const response = await fetch(`/api/v1/speedlab/probes/${id}`, {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Speed Lab probe fetch failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as { state: string; summary: SpeedLabSummary };
}

export async function cancelSpeedLabProbe(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(`/api/v1/speedlab/probes/${id}`, {
    method: "DELETE",
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok && response.status !== 404) {
    throw new APIError(
      response.status,
      `Speed Lab probe cancel failed (HTTP ${response.status}).`,
    );
  }
}

// UPnP / NAT-PMP / PCP / Wake types — P065 surface.

export type UPnPProtocol = "upnp" | "nat-pmp" | "pcp";

export interface UPnPNetwork {
  networkRef: string;
  protocols: UPnPProtocol[];
  ttlSec: number;
  allowedClients?: string[];
}

export interface UPnPMapping {
  id: string;
  networkRef: string;
  protocol: UPnPProtocol;
  transport?: "tcp" | "udp";
  clientIp: string;
  externalPort: number;
  internalPort: number;
  internalHost: string;
  expiresAt: string;
  createdAt: string;
  source: string;
}

export interface UPnPStats {
  networks: number;
  mappings: number;
  observedAt: string;
  stopped: boolean;
}

export interface UPnPFrontendsStatus {
  running: boolean;
  ifaces?: string[];
  networks?: string[];
}

export interface UPnPFrontendsCounters {
  running: boolean;
  startedAt?: string;
  boundIfaces?: string[];
  externalIpv4?: string;
  requestsTotal: number;
  requestsDenied: number;
  mappingsCreated: number;
}

export interface UPnPRejection {
  at: string;
  protocol: string;
  clientIp: string;
  networkRef?: string;
  reason: string;
}

export interface UPnPFrontends {
  status: UPnPFrontendsStatus;
  counters: UPnPFrontendsCounters;
  rejections: UPnPRejection[];
}

export interface UPnPState {
  stats: UPnPStats;
  networks: UPnPNetwork[];
  mappings: UPnPMapping[];
  frontends?: UPnPFrontends;
}

export interface WakeResult {
  target: string;
  broadcast: string;
  port: number;
  packets: number;
  bytes: number;
  sentAt: string;
  duration: string;
  status: string;
  observation: string;
}

export async function listUPnPState(
  token: string,
  signal: AbortSignal,
): Promise<UPnPState> {
  const response = await fetch("/api/v1/upnp/state", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `UPnP state failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as UPnPState;
}

export async function enableUPnPNetwork(
  token: string,
  body: UPnPNetwork,
  iface: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/upnp/networks/${encodeURIComponent(body.networkRef)}`,
    {
      method: "PUT",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({ network: body, iface }),
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `UPnP enable failed (HTTP ${response.status}).`,
    );
  }
}

export async function disableUPnPNetwork(
  token: string,
  ref: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/upnp/networks/${encodeURIComponent(ref)}`,
    {
      method: "DELETE",
      headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `UPnP disable failed (HTTP ${response.status}).`,
    );
  }
}

export async function revokeUPnPMapping(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/upnp/mappings/${encodeURIComponent(id)}`,
    {
      method: "DELETE",
      headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `UPnP revoke failed (HTTP ${response.status}).`,
    );
  }
}

// DHCP lease observation (beta.4): read-only view of what
// the DHCP server actually persists. The API may be missing
// (older agent) — callers fall back to the derived view.
export interface DhcpLeaseRow {
  mac: string;
  ip: string;
  hostname?: string;
  expiry: number;
}

export interface DhcpLeases {
  leases: DhcpLeaseRow[];
  source: string;
  observedAt: string;
  error?: string;
}

export async function listDhcpLeases(
  token: string,
  signal: AbortSignal,
): Promise<DhcpLeases> {
  const response = await fetch("/api/v1/dhcp/leases", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `DHCP leases failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as DhcpLeases;
}

// WAN management (beta.4): staged provider configuration, kernel
// observation, and journal-first Safe Apply (PPPoE / plain L2TP
// included). Passwords are one-shot: the backend seals them into the
// vault and only references persist.
export interface WanProvider {
  id: string;
  name: string;
  link: string;
  mode: "dhcp" | "static" | "pppoe" | "l2tp";
  mac?: { source: string; address?: string };
  mtu?: {
    mtu?: number;
    mru?: number;
    mssClamp?: boolean;
    mssClampPMTU?: boolean;
  };
  enabled: boolean;
  static?: { address: string; gateway?: string; dnsServers?: string[] };
  pppoe?: {
    username: string;
    passwordRef: string;
    serviceName?: string;
    acName?: string;
    keepalive?: number;
  };
  l2tp?: {
    server: string;
    username: string;
    passwordRef: string;
    keepalive?: number;
  };
}

export interface WanProvidersDoc {
  providers: WanProvider[];
  applied: boolean;
  note?: string;
  observedAt: string;
}

export interface WanObservation {
  link: string;
  up: boolean;
  mtu: number;
  hardware?: string;
  ipv4?: string[];
  ipv6?: string[];
  defaultRouteV4?: string;
  observedAt: string;
}

export interface WanStatusDoc {
  observations: WanObservation[];
  observedAt: string;
}

export interface WanDiagnosticsDoc {
  provider: WanProvider;
  device?: string;
  units?: Record<string, string>;
  observation?: WanObservation;
  observedAt: string;
}

async function wanWrite(
  token: string,
  method: "PUT" | "POST" | "DELETE",
  path: string,
  body: unknown,
  what: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(`/api/v1/wan/${path}`, {
    method,
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    const detail = await response.text().catch(() => "");
    throw new APIError(
      response.status,
      `${what} failed (HTTP ${response.status}). ${detail}`,
    );
  }
}

export async function stageWanProvider(
  token: string,
  provider: WanProvider,
  password: string,
  signal: AbortSignal,
): Promise<void> {
  const body: Record<string, unknown> = { provider };
  if (password !== "") {
    body.password = password;
  }
  await wanWrite(
    token,
    "PUT",
    `providers/${encodeURIComponent(provider.id)}`,
    body,
    "WAN stage",
    signal,
  );
}

export async function removeWanProvider(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<void> {
  await wanWrite(
    token,
    "DELETE",
    `providers/${encodeURIComponent(id)}`,
    undefined,
    "WAN remove",
    signal,
  );
}

export async function applyWanProvider(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<{ transactionId?: string; phase?: string }> {
  const response = await fetch("/api/v1/wan/apply", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify({ id }),
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    const detail = await response.text().catch(() => "");
    throw new APIError(
      response.status,
      `WAN apply failed (HTTP ${response.status}). ${detail}`,
    );
  }
  return (await response.json()) as { transactionId?: string; phase?: string };
}

export async function wanTxControl(
  token: string,
  action: "confirm" | "rollback",
  transactionId: string,
  signal: AbortSignal,
): Promise<void> {
  await wanWrite(
    token,
    "POST",
    action,
    { transactionId },
    `WAN ${action}`,
    signal,
  );
}

export async function diagnoseWanProvider(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<WanDiagnosticsDoc> {
  const response = await fetch(
    `/api/v1/wan/providers/${encodeURIComponent(id)}/diagnostics`,
    {
      headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `WAN diagnostics failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as WanDiagnosticsDoc;
}

export async function listWanProviders(
  token: string,
  signal: AbortSignal,
): Promise<WanProvidersDoc> {
  const response = await fetch("/api/v1/wan/providers", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `WAN providers failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as WanProvidersDoc;
}

export async function fetchWanStatus(
  token: string,
  signal: AbortSignal,
): Promise<WanStatusDoc> {
  const response = await fetch("/api/v1/wan/status", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `WAN status failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as WanStatusDoc;
}

// Firewall management (beta.4): typed rule CRUD on the
// exclusively-owned inet duckos_fw table (forward rules
// only), plus the read-only kernel snapshot.
export interface FirewallRule {
  id: string;
  enabled: boolean;
  action: "accept" | "drop" | "reject";
  direction: "forward";
  protocol: "tcp" | "udp" | "any";
  srcPrefix?: string;
  dstPrefix?: string;
  dstPort?: number;
  inIface?: string;
  outIface?: string;
  comment?: string;
}

export interface FirewallTxJob {
  transactionId?: string;
  phase?: string;
}

export interface FirewallRulesConfig {
  rules: FirewallRule[];
  store?: string;
  revision?: string;
  transaction?: FirewallTxJob;
  confirmWindow?: number;
  observedAt: string;
}

export async function firewallTxControl(
  token: string,
  action: "confirm" | "rollback",
  transactionId: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(`/api/v1/firewall/rules/${action}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify({ transactionId }),
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Firewall ${action} failed (HTTP ${response.status}).`,
    );
  }
}

export interface FirewallObservedSnapshot {
  objects: unknown[];
  empty: boolean;
  observedAt: string;
  error?: string;
}

export async function listFirewallRules(
  token: string,
  signal: AbortSignal,
): Promise<FirewallRulesConfig> {
  const response = await fetch("/api/v1/firewall/rules", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Firewall rules failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as FirewallRulesConfig;
}

export async function listFirewallObserved(
  token: string,
  signal: AbortSignal,
): Promise<FirewallObservedSnapshot> {
  const response = await fetch("/api/v1/firewall/rules/observed", {
    headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Firewall observation failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as FirewallObservedSnapshot;
}

export async function putFirewallRule(
  token: string,
  rule: FirewallRule,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/firewall/rules/${encodeURIComponent(rule.id)}`,
    {
      method: "PUT",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({ rule }),
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    const detail = await response.text().catch(() => "");
    throw new APIError(
      response.status,
      `Firewall rule apply failed (HTTP ${response.status}). ${detail}`,
    );
  }
}

export async function deleteFirewallRule(
  token: string,
  id: string,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/firewall/rules/${encodeURIComponent(id)}`,
    {
      method: "DELETE",
      headers: { Accept: "application/json", Authorization: `Bearer ${token}` },
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Firewall rule delete failed (HTTP ${response.status}).`,
    );
  }
}

export async function setFirewallRuleEnabled(
  token: string,
  id: string,
  enabled: boolean,
  signal: AbortSignal,
): Promise<void> {
  const response = await fetch(
    `/api/v1/firewall/rules/${encodeURIComponent(id)}/enabled`,
    {
      method: "PUT",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({ enabled }),
      cache: "no-store",
      credentials: "omit",
      signal,
    },
  );
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Firewall rule update failed (HTTP ${response.status}).`,
    );
  }
}

export async function sendWake(
  token: string,
  body: {
    target: string;
    broadcast?: string;
    port?: number;
    packets?: number;
    source?: string;
    reason?: string;
  },
  signal: AbortSignal,
): Promise<WakeResult> {
  const response = await fetch("/api/v1/wake/send", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(body),
    cache: "no-store",
    credentials: "omit",
    signal,
  });
  if (!response.ok) {
    throw new APIError(
      response.status,
      `Wake send failed (HTTP ${response.status}).`,
    );
  }
  return (await response.json()) as WakeResult;
}
