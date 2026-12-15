import { APIClient, type FetchOptions } from "./client";

export interface RouterKeyRef {
  vaultId: string;
  revision: string;
  keyId: string;
}
export interface RouterOutbound {
  id: string;
  protocol: "socks" | "vless-tls";
  address: string;
  port: number;
  credential?: RouterKeyRef;
  serverName?: string;
  caBundle?: RouterKeyRef;
}
export interface RouterRule {
  domains?: string[];
  cidrs?: string[];
  outbound: string;
}
export interface RouterClient {
  id: string;
  interfaceId: string;
  sources: string[];
  defaultOutbound: string;
  dnsResolver: string;
  dnsOutbound: string;
  onFailure: "fail-closed";
  rules?: RouterRule[];
}
export interface RouterIntent {
  version: 1;
  ipv6Mode: "explicit-only";
  outbounds: RouterOutbound[];
  clients: RouterClient[];
}
export interface NetworkDocument {
  version: number;
  interfaces: Array<{
    id: string;
    name: string;
    role: string;
    addresses: string[];
  }>;
  dns?: {
    upstreams?: string[];
    records?: Array<{ name: string; address: string }>;
    leakProtection?: { mode: "off" | "redirect" };
  };
  xrayRouting?: RouterIntent;
  [key: string]: unknown;
}
export interface RouterRuntimeStatus {
  available: boolean;
  configured: boolean;
  runtimeActive: boolean;
  clientCount: number;
  generalUdpAvailable: boolean;
  automaticFallbackAvailable: boolean;
}
export interface NetworkCurrent {
  revision: string;
  configuration: NetworkDocument;
  reconciled: boolean;
  startup: string;
  router?: RouterRuntimeStatus;
}
export interface NetworkDiff {
  baseRevision: string;
  candidateRevision?: string;
  diffDigest: string;
  findings: Array<{
    code: string;
    severity: string;
    object?: string;
    detail?: string;
  }>;
}
export interface NetworkTransaction {
  id: string;
  phase: string;
  deadline: string;
  remainingMs: number;
  supportedActions: string[];
}
export interface NetworkTransactionStatus {
  current: { id: string };
  pending?: NetworkTransaction;
  outcomes?: Array<{ transactionId: string; result: string }>;
}
export interface NetworkReceipt {
  transactionId: string;
  phase: string;
  receipt?: { outcome: string; newRevision: string };
}

const bounded = (options: FetchOptions = {}): FetchOptions => ({
  ...options,
  signal: options.signal
    ? AbortSignal.any([options.signal, AbortSignal.timeout(30_000)])
    : AbortSignal.timeout(30_000),
});

export const routerProxyAPI = {
  current: (client: APIClient, options: FetchOptions = {}) =>
    client.fetch<NetworkCurrent>(
      `${APIClient.ENDPOINTS.config}/current`,
      null,
      bounded(options),
    ),
  status: (client: APIClient, options: FetchOptions = {}) =>
    client.fetch<NetworkTransactionStatus>(
      APIClient.ENDPOINTS.configStatus,
      null,
      bounded(options),
    ),
  diff: (client: APIClient, expected: string, candidate: NetworkDocument) =>
    client.fetch<NetworkDiff>(APIClient.ENDPOINTS.configDiff, null, {
      method: "POST",
      body: { expected, candidate },
    }),
  apply: (
    client: APIClient,
    requestId: string,
    expected: string,
    candidate: NetworkDocument,
  ) =>
    client.fetch<NetworkReceipt>(APIClient.ENDPOINTS.configApply, null, {
      method: "POST",
      body: {
        requestId,
        expected,
        candidate,
        reason: "router.proxy.configure",
        windowSeconds: 120,
      },
    }),
  confirm: (client: APIClient, id: string) =>
    client.fetch<NetworkReceipt>(
      `${APIClient.ENDPOINTS.configConfirm}/${encodeURIComponent(id)}`,
      null,
      { method: "POST" },
    ),
  rollback: (client: APIClient, id: string) =>
    client.fetch<NetworkReceipt>(
      `${APIClient.ENDPOINTS.configRollback}/${encodeURIComponent(id)}`,
      null,
      { method: "POST" },
    ),
};
