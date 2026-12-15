/**
 * DuckOS V1 — public-API contract types.
 *
 * These types mirror the shapes the backend actually returns.
 * Each type matches the canonical envelope defined in
 * internal/object/object.go and internal/api/*.go. Where the
 * backend uses `any` (Desired / Observed), the type system
 * uses `unknown` so the dashboard does not lie about what it
 * parsed; UI code is responsible for narrowing before
 * rendering.
 *
 * Crucially: this file deliberately only describes what the
 * production surface emits. Where a documented verb is absent
 * (e.g. an extra sort key), the type does not include it.
 */
export interface ObjectRef {
  kind: string;
  id: string;
  revision?: string;
}

export type Availability =
  | "available"
  | "experimental"
  | "hardware-pending"
  | "credential-pending"
  | "unsupported"
  | "unknown";

export interface PermissionSet {
  observe: boolean;
  configure: boolean;
  action: boolean;
  exportSecret: boolean;
  delete?: boolean;
}

export interface OwnerRef {
  kind?: string;
  id?: string;
  name?: string;
}

export interface CollectionIssue {
  source: string;
  reasonId: string;
  detail?: string;
}

export interface ViewObject {
  ref: ObjectRef;
  displayName: string;
  desired: unknown;
  observed?: unknown;
  availability: Availability;
  owner?: OwnerRef;
  supportedActions: string[];
  permissions: PermissionSet;
  tags?: string[];
  updatedAt?: string;
}

export interface Collection {
  snapshotId: string;
  cursor?: string;
  total?: number;
  complete: boolean;
  issues?: CollectionIssue[];
  items: ViewObject[];
}

export const SUPPORTED_OBJECT_KINDS = [
  "network.interface",
  "network.route",
  "network.firewall.rule",
  "network.firewall.set",
  "network.lease",
  "network.address",
  "wireguard.server",
  "wireguard.peer",
  "xray.server",
  "xray.user",
  "xray.profile",
  "xray.subscription",
  "qos.class",
  "dns.zone",
  "dns.upstreams",
  "dns.policy",
  "dhcp.subnet",
  "bgp.peer",
  "ospf.area",
  "isis.area",
  "route.map",
] as const;

export type SupportedObjectKind = (typeof SUPPORTED_OBJECT_KINDS)[number];

/* — Config transaction (Safe Apply) — */

/*
 * Safe Apply wire contract — mirrors the Go types exactly
 * (internal/engine/config.go: ConfigStatus, PublicTransaction,
 * ApplyOutcome, PublicReceipt, ConfigDiff). The adaptation from these
 * payloads to UI-facing views lives in ONE place: api/configContract.ts.
 */

/** Go state.Outcome — a durable coordinator receipt. */
export interface ConfigOutcome {
  transactionId: string;
  before: string;
  candidate: string;
  result: string;
  completedAt: string;
}

/** Go engine.RevisionSummary. */
export interface ConfigRevisionSummary {
  id: string;
  createdAt: string;
}

/** Go engine.PublicTransaction — the pending transaction view. */
export interface ConfigTransaction {
  completedAt?: string;
  id: string;
  baseRevision: string;
  candidate: ConfigRevisionSummary;
  /** Server phase: prepared | applying | awaiting-confirmation | rolling-back | recovery-required. */
  phase: string;
  /** Absolute UTC deadline (ISO string); empty for non-confirmable phases. */
  deadline: string;
  /** Monotonic remaining duration so the UI never trusts client clocks alone. */
  remainingMs: number;
  /** Server-authoritative actions: "confirm" and/or "rollback". */
  supportedActions: string[];
  requestId?: string;
}

/** Go engine.ServerTime — clock re-sync anchor. */
export interface ConfigServerTime {
  now: string;
  epochMs: number;
}

/** Go engine.ConfigStatus — GET /api/v1/config/status payload. */
export interface ConfigStatus {
  restoreRequestId?: string;
  version: number;
  updatedAt: string;
  current: ConfigRevisionSummary;
  pending?: ConfigTransaction;
  outcomes?: ConfigOutcome[];
  history?: ConfigRevisionSummary[];
  serverTime: ConfigServerTime;
}

/** Go engine.ApplyOutcome — Confirm/Rollback response payload. */
export interface ConfigApplyOutcome {
  transactionId: string;
  phase: string;
  receipt?: {
    transactionId: string;
    baseRevision: string;
    newRevision: string;
    completedAt: string;
    outcome: string;
  };
  findings?: Array<{ code: string; severity: string; detail?: string }>;
  requestId?: string;
}

export interface ConfigDiffRequest {
  /** The new desired configuration. Server validates it. */
  desired: ConfigIntent;
}

export interface ConfigIntent {
  objects?: Array<{
    kind: SupportedObjectKind;
    id?: string;
    desired: unknown;
    /** Optional revision precondition (CAS). */
    revision?: string;
  }>;
}

/*
 * Diff/Apply/Confirm/Rollback payloads. The Engine's real shapes are
 * mirrored below (ConfigDiff → diffDigest/baseRevision/findings;
 * PublicTransaction → id + ISO deadline; ApplyOutcome → transactionId +
 * receipt). The editors' legacy `changes/issues/blastRadius` view is a
 * UI-side summary — when the backend payload carries it the contract
 * adapter surfaces it, but the transaction flow never depends on it.
 */
export interface ConfigDiffResponse {
  /** Go engine.ConfigDiff.baseRevision — the precondition for Apply. */
  baseRevision?: string;
  candidateRevision?: string;
  diffDigest?: string;
  findings?: Array<{ code: string; severity: string; detail?: string }>;
  /** Legacy editor summary (fixture/dev shapes); optional. */
  changes?: Array<{
    kind: string;
    id: string;
    before: unknown;
    after: unknown;
    risk: "R" | "C" | "I";
  }>;
  issues?: Array<{ kind: string; id: string; reason: string }>;
  blastRadius?: Array<{ kind: string; count: number }>;
}

export interface ConfigApplyRequest {
  /** The composed desired objects (the API composes the candidate). */
  desired?: ConfigIntent;
  /** Optimistic-concurrency precondition: the diff's baseRevision. */
  expected?: string;
  /** Explicit commit-confirmed window in seconds (Go windowSeconds). */
  windowSeconds?: number;
}

/**
 * Go engine.PublicTransaction — POST /api/v1/config/apply response
 * (HTTP 202 with an active transaction, HTTP 200 with a synchronously
 * terminal one). The deadline is an absolute ISO string; remainingMs
 * is the server-computed remainder.
 */
export interface ConfigApplyResponse {
  completedAt?: string;
  id: string;
  baseRevision: string;
  candidate?: ConfigRevisionSummary;
  phase: string;
  deadline: string;
  remainingMs: number;
  supportedActions?: string[];
  requestId?: string;
}

export interface ConfigConfirmRequest {
  transactionId: string;
}

/** Confirm responses carry the Go engine.ApplyOutcome shape. */
export type ConfigConfirmResponse = ConfigApplyOutcome;

export interface ConfigRollbackRequest {
  transactionId: string;
  reason?: string;
}

/** Rollback responses carry the Go engine.ApplyOutcome shape. */
export type ConfigRollbackResponse = ConfigApplyOutcome;

/* — WireGuard Server / Peer views (public projection) — */

export interface WireguardServerView {
  ref: ObjectRef;
  displayName: string;
  interface: string;
  listenPort: number;
  addresses: string[];
  dns?: string[];
  mtu?: number;
  /** sha256 hex of the public key, never the raw bytes. */
  publicKeyDigest: string;
  /** True iff the server has a stored private key. */
  hasPrivateKey: boolean;
  peerCount: number;
  availability: Availability;
  supportedActions: string[];
  permissions: PermissionSet;
  tags?: string[];
  updatedAt?: string;
}

export interface WireguardPeerView {
  ref: ObjectRef;
  serverRef: ObjectRef;
  displayName: string;
  /** sha256 hex digest of the public key. */
  publicKeyDigest: string;
  hasPresharedKey: boolean;
  allowedIPs: string[];
  endpoint?: string;
  persistentKeepalive?: number;
  expiresAt?: string;
  intent: string;
  enabled: boolean;
  availability: Availability;
  supportedActions: string[];
  permissions: PermissionSet;
  tags?: string[];
  updatedAt?: string;
}

/* — Xray Center node views (mirrors xnode.Manager.List) — */
export interface XrayNodeView {
  id: string;
  name: string;
  kind: string;
  endpoint?: string;
  version?: string;
  capabilities?: string[];
  status: "pending" | "active" | "suspended" | "stale" | "revoked";
  enrolledAt?: string;
  lastSeenAt?: string;
  lastError?: string;
}

export interface XrayGroupView {
  id: string;
  name: string;
  format: string;
  enabled: boolean;
  members: Array<{
    nodeId?: string;
    serverId: string;
    userId: string;
    displayName: string;
    enabled: boolean;
  }>;
}

/* — Xray views — */

export interface XrayServerView {
  ref: ObjectRef;
  displayName: string;
  protocol: string;
  listen: string;
  port: number;
  userCount: number;
  availability: Availability;
  supportedActions: string[];
  permissions: PermissionSet;
}

export interface XrayUserView {
  ref: ObjectRef;
  serverRef: ObjectRef;
  displayName: string;
  used: string;
  quota?: number;
  availability: Availability;
  supportedActions: string[];
  permissions: PermissionSet;
}

/* — Doctor — */

export interface DoctorFinding {
  component: string;
  severity:
    "info" | "warn" | "warning" | "error" | "critical" | "fatal" | string;
  code: string;
  message?: string;
  description?: string;
  evidence?: unknown;
}

/* — Topology — */

export interface TopologyNode {
  id: string;
  kind: string;
  label: string;
}

export interface TopologyEdge {
  from: string;
  to: string;
  kind: string;
}

/* — Multi-WAN — */

export interface UplinkStatus {
  name: string;
  type?: string;
  role?: "primary" | "secondary" | "fallback" | string;
  state?: string;
  health?: "healthy" | "degraded" | "failed" | "unknown" | string;
  gateway?: string;
  ipv4?: string;
  ipv6?: string;
  mtu?: number;
}
