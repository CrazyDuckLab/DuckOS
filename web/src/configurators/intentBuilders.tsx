/**
 * DuckOS V1 — per-kind intent builders + form bindings.
 *
 * Maps each `SupportedObjectKind` (and a few legacy per-area kinds)
 * to the typed create/edit form component plus the
 * `ConfigIntent` builder that turns the form's values into the
 * Safe Apply body.
 *
 * The dashboard NEVER invents fields the backend doesn't know.
 * Each binding declares its own typed `V`; the public `KindBinding`
 * interface uses `unknown` so any kind can be stored in the
 * BINDINGS map. Internal narrowing happens at the binding's own
 * type-safe functions.
 *
 * Destructive actions (delete) are also expressed as
 * `ConfigIntent.objects[]` with `desired: null` so the Engine can
 * validate, apply, and roll back through the same transaction
 * flow as create/edit.
 */
import { createElement, type ReactNode } from "react";
import type { ConfigIntent, SupportedObjectKind } from "../api/types";
import type { Messages } from "../i18n/messages";
import { APIClient, type FetchResult } from "../api/client";
import {
  BgpPeerForm,
  DhcpScopeForm,
  DnsZoneForm,
  FirewallRuleForm,
  InterfaceEditForm,
  QosClassForm,
  RouteMapForm,
  VlanCreateForm,
  WireguardPeerCreateForm,
  WireguardServerCreateForm,
  XrayServerCreateForm,
} from "./Forms";

export interface KindFormProps {
  initial?: unknown;
  onChange: (next: unknown) => void;
}

export interface KindBinding {
  /**
   * Title shown in the create dialog header. Returns the localized title
   * for the given bundle so the binding can render in any locale without
   * the consumer having to do string-key lookup.
   */
  createTitle: (bundle: Messages) => string;
  editTitle: (bundle: Messages) => string;
  deleteTitle: (bundle: Messages) => string;
  /** Render the create form. The returned ReactNode must call
   * `onChange(typedValue)` whenever a field changes. */
  CreateForm: (props: { onChange: (next: unknown) => void }) => ReactNode;
  /** Render the edit form, seeded with `initial`. */
  EditForm: (props: KindFormProps) => ReactNode;
  intentForCreate: (value: unknown) => ConfigIntent;
  intentForUpdate: (
    id: string,
    value: unknown,
    revision?: string,
  ) => ConfigIntent;
  intentForDelete: (id: string, revision?: string) => ConfigIntent;
  /** Return true when a typed value is structurally valid for
   * submission. The ConfiguratorShell gates Apply on this. */
  validate: (value: unknown) => boolean;
  help?: ReactNode;
  /**
   * Direct channel for kinds whose backend is a dedicated API surface
   * (WireGuard peer CRUD) rather than the config Safe Apply diff.
   * When set, the dialog renders this as the apply action and skips
   * the config-intent path entirely — the backend refuses
   * "wireguard.peer" in the config diff (live witness: "unsupported
   * desired object kind").
   */
  direct?: {
    label?: string;
    dangerous?: boolean;
    run: (
      mode: "create" | "edit" | "delete",
      id: string,
      value: unknown,
      client: APIClient,
    ) => Promise<FetchResult<unknown>>;
  };
}

/* — Helper to bind a typed form component to a KindBinding — */
function bind<V>(config: {
  createTitle: (bundle: Messages) => string;
  editTitle: (bundle: Messages) => string;
  deleteTitle: (bundle: Messages) => string;
  Form: React.ComponentType<{
    initial: V;
    onChange: (next: V) => void;
  }>;
  intentForCreate: (value: V) => ConfigIntent;
  intentForUpdate: (id: string, value: V, revision?: string) => ConfigIntent;
  intentForDelete: (id: string, revision?: string) => ConfigIntent;
  validate: (value: V) => boolean;
  initial: V;
  help?: ReactNode;
  direct?: KindBinding["direct"];
}): KindBinding {
  return {
    createTitle: config.createTitle,
    editTitle: config.editTitle,
    deleteTitle: config.deleteTitle,
    help: config.help,
    direct: config.direct,
    CreateForm: ({ onChange }) =>
      createElement(config.Form, {
        initial: config.initial,
        onChange: (next: V) => onChange(next),
      }),
    EditForm: ({ initial, onChange }) => {
      const seed: V = (initial as V | undefined) ?? config.initial;
      return createElement(config.Form, {
        initial: seed,
        onChange: (next: V) => onChange(next),
      });
    },
    intentForCreate: (v) => config.intentForCreate(v as V),
    intentForUpdate: (id, v, rev) => config.intentForUpdate(id, v as V, rev),
    intentForDelete: config.intentForDelete,
    validate: (v) => config.validate(v as V),
  };
}

/* — network.interface — */
const interfaceBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createInterface,
  editTitle: (b) => b.intent.editInterface,
  deleteTitle: (b) => b.intent.deleteInterface,
  Form: InterfaceEditForm,
  initial: {
    name: "",
    adminState: "auto",
    mtu: 1500,
    ipv4: "",
    ipv4Prefix: 24,
    ipv6: "",
    ipv6Prefix: 64,
  },
  intentForCreate: (v) => ({
    objects: [{ kind: "network.interface", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "network.interface", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.interface", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.name === "string" &&
    v.name.length > 0 &&
    v.mtu >= 64 &&
    v.mtu <= 9000,
  help: "Interface changes take effect after Safe Apply confirms. The dashboard never restarts interfaces without explicit operator action.",
});

/* — network.firewall.rule — */
const firewallRuleBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createFirewallRule,
  editTitle: (b) => b.intent.editFirewallRule,
  deleteTitle: (b) => b.intent.deleteFirewallRule,
  Form: FirewallRuleForm,
  initial: {
    chain: "input",
    action: "accept",
    protocol: "any",
    srcCidr: "",
    dstCidr: "",
    srcPort: 0,
    dstPort: 0,
    iface: "any",
    enabled: true,
    comment: "",
  },
  intentForCreate: (v) => ({
    objects: [{ kind: "network.firewall.rule", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "network.firewall.rule", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.firewall.rule", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.chain === "string" &&
    v.chain.length > 0 &&
    typeof v.action === "string" &&
    v.action.length > 0,
  help: "Firewall rules are evaluated in display order. Editing or deleting a rule is committed through Safe Apply and is reversible within the commit-confirmed window.",
});

/* — wireguard.server — */
const wireguardServerBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createWireguardServer,
  editTitle: (b) => b.intent.editWireguardServer,
  deleteTitle: (b) => b.intent.deleteWireguardServer,
  Form: WireguardServerCreateForm,
  initial: {
    displayName: "",
    interface: "wg0",
    listenPort: 51820,
    addresses: ["10.66.66.1/24"],
    dns: [],
    mtu: 1420,
  },
  intentForCreate: (v) => ({
    objects: [{ kind: "wireguard.server", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "wireguard.server", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "wireguard.server", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.interface === "string" &&
    v.interface.length > 0,
  help: "The server's private key is generated by the Agent during creation. Private keys are never visible to the dashboard; export through VaultExport.",
});

/* — wireguard.peer — */
const wireguardPeerBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createWireguardServer,
  editTitle: (b) => b.intent.editWireguardPeer,
  deleteTitle: (b) => b.intent.deleteWireguardServer,
  Form: WireguardPeerCreateForm,
  initial: {
    serverId: "",
    displayName: "",
    publicKey: "",
    allowedIPs: ["10.66.66.2/32"],
    endpoint: "",
    persistentKeepalive: 25,
    enabled: true,
  },
  intentForCreate: (v) => ({
    objects: [{ kind: "wireguard.peer", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "wireguard.peer", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "wireguard.peer", id, desired: null, revision }],
  }),
  // The peer CRUD backend is the dedicated /api/v1/wireguard surface,
  // not the config Safe Apply diff: the diff refuses the kind
  // ("unsupported desired object kind" — live witness on the installed
  // dashboard). The dialog routes create/edit/delete here directly.
  direct: {
    run: async (mode, id, value, client) => {
      const v = value as {
        serverId?: string;
        displayName?: string;
        publicKey?: string;
        allowedIPs?: string[];
        endpoint?: string;
        persistentKeepalive?: number;
        enabled?: boolean;
      };
      const body: Record<string, unknown> & { id?: string } = {
        serverId: v.serverId,
        name: v.displayName,
        publicKey: v.publicKey,
        // The textarea stores one prefix per line; the API expects the
        // string array. A 422 here surfaced the form's raw string.
        allowedIPs: Array.isArray(v.allowedIPs)
          ? v.allowedIPs
          : String(v.allowedIPs ?? "")
              .split(/[\n,]+/)
              .map((x) => x.trim())
              .filter(Boolean),
        endpoint: v.endpoint,
        persistentKeepalive: v.persistentKeepalive,
        enabled: v.enabled ?? true,
        // The peer's isolation policy is a canonical backend enum; the
        // dialog's allowedIPs-driven custom mode matches the site-to-site
        // peers the operator manages here.
        intent: "custom",
      };
      if (mode === "create") {
        // The backend requires a canonical peer id (32 hex) on create;
        // the catalog generates none — the caller supplies it.
        const peer = {
          ...body,
          id: (body.id ?? crypto.randomUUID().replaceAll("-", "")) as string,
        };
        const r = await client.wireguardCreatePeer(peer);
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? "peer create refused",
              status: r.status,
            };
      }
      if (mode === "edit") {
        // The edit form omits the server field (a peer belongs to one
        // server); the PUT body must still carry the serverId — resolve
        // it from the catalog record (live witness: "wireguard peer
        // requires a server id" bricked every peer edit).
        let serverRef = v.serverId;
        if (!serverRef) {
          const existing = await client.wireguardPeer(id);
          if (
            existing.ok &&
            existing.data &&
            typeof existing.data === "object"
          ) {
            serverRef = (existing.data as unknown as Record<string, unknown>)
              .serverId as string;
          }
        }
        const r = await client.wireguardUpdatePeer(id, {
          ...body,
          id,
          serverId: serverRef,
        });
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? `peer update: HTTP ${r.status}`,
              status: r.status,
            };
      }
      const r = await client.wireguardDeletePeer(id);
      return r.ok
        ? { ok: true as const, data: r.data, age: 0 }
        : {
            ok: false as const,
            reason: "failed" as const,
            message: r.message ?? "peer delete refused",
            status: r.status,
          };
    },
  },
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.publicKey === "string" &&
    v.publicKey.length > 0 &&
    Array.isArray(v.allowedIPs) &&
    v.allowedIPs.length > 0,
  help: "Public keys are required. The dashboard shows sha256 digests; paste the raw base64 key here only on creation.",
});

/* — xray.server — the backend is the dedicated /api/v1/xray surface
 * (full CRUD proxied to the agent); the config diff refused the kind
 * ("unsupported desired object kind"), so the dialog routes
 * create/edit/delete directly, like the WireGuard peer. The PUT body
 * carries the FULL server (the handler upserts the whole record) —
 * transport/security/enabled ride from the stored row. */
const xrayServerBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createXrayServer,
  editTitle: (b) => b.intent.editXrayServer,
  deleteTitle: (b) => b.intent.deleteXrayServer,
  Form: XrayServerCreateForm,
  initial: { displayName: "", protocol: "vless", listen: "0.0.0.0", port: 443 },
  intentForCreate: (v) => ({ objects: [{ kind: "xray.server", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "xray.server", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "xray.server", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof (v as { displayName?: string } | undefined)?.displayName ===
      "string" && (v as { displayName: string }).displayName.length > 0,
  direct: {
    run: async (mode, id, value, client) => {
      const v = (value ?? {}) as {
        displayName?: string;
        name?: string;
        protocol?: string;
        listen?: string;
        port?: number;
        // Stored-row fields the form does not render — preserved.
        transport?: string;
        security?: string;
        enabled?: boolean;
      };
      const full = {
        id,
        name: v.displayName ?? v.name ?? "",
        protocol: v.protocol ?? "vless",
        transport: v.transport ?? "tcp",
        security: v.security ?? "none",
        listen: v.listen ?? "0.0.0.0",
        port: typeof v.port === "number" ? v.port : 443,
        enabled: v.enabled ?? true,
      };
      if (mode === "create") {
        const created = {
          ...full,
          id: crypto.randomUUID().replaceAll("-", ""),
        };
        const r = await client.xrayCreateServer(created);
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? "xray server create refused",
              status: r.status,
            };
      }
      if (mode === "edit") {
        const r = await client.xrayUpdateServer(id, full);
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? `xray server update: HTTP ${r.status}`,
              status: r.status,
            };
      }
      const r = await client.xrayDeleteServer(id);
      return r.ok
        ? { ok: true as const, data: r.data, age: 0 }
        : {
            ok: false as const,
            reason: "failed" as const,
            message: r.message ?? "xray server delete refused",
            status: r.status,
          };
    },
  },
});

/* — qos.class — */
const qosClassBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createQosClass,
  editTitle: (b) => b.intent.editQosClass,
  deleteTitle: (b) => b.intent.deleteQosClass,
  Form: QosClassForm,
  initial: { displayName: "", rateKbps: 1000, priority: 4, enabled: true },
  intentForCreate: (v) => ({ objects: [{ kind: "qos.class", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "qos.class", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "qos.class", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.rateKbps === "number" &&
    v.rateKbps > 0,
  help: "Class objects commit through the QoS plan surface (P067): the plan generator renders the tc steps from the committed classes and the apply runs through the QoS Safe Apply.",
});

/* — dns.zone — the desired shape mirrors the compose contract
 * ({name, address}); the delete resolves by record name. */
const dnsZoneBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createDnsZone,
  editTitle: (b) => b.intent.editDnsZone,
  deleteTitle: (b) => b.intent.deleteDnsZone,
  Form: DnsZoneForm,
  initial: { name: "", address: "" },
  intentForCreate: (v) => ({ objects: [{ kind: "dns.zone", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "dns.zone", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "dns.zone", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.name === "string" &&
    v.name.length > 0 &&
    typeof v.address === "string" &&
    v.address.length > 0,
});

/* — dhcp.subnet — */
const dhcpSubnetBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createDhcpScope,
  editTitle: (b) => b.intent.editDhcpScope,
  deleteTitle: (b) => b.intent.deleteDhcpScope,
  Form: DhcpScopeForm,
  initial: {
    subnet: "",
    rangeStart: "",
    rangeEnd: "",
    gateway: "",
    leaseSeconds: 3600,
  },
  intentForCreate: (v) => ({ objects: [{ kind: "dhcp.subnet", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "dhcp.subnet", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "dhcp.subnet", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.subnet === "string" &&
    v.subnet.length > 0 &&
    typeof v.rangeStart === "string" &&
    v.rangeStart.length > 0 &&
    typeof v.rangeEnd === "string" &&
    v.rangeEnd.length > 0,
});

/* — bgp.peer — */
const bgpPeerBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createBgpPeer,
  editTitle: (b) => b.intent.editBgpPeer,
  deleteTitle: (b) => b.intent.deleteBgpPeer,
  Form: BgpPeerForm,
  initial: {
    displayName: "",
    remoteAddr: "",
    remoteAs: 64512,
    localAs: 64512,
    password: "",
    enabled: true,
  },
  intentForCreate: (v) => ({ objects: [{ kind: "bgp.peer", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "bgp.peer", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "bgp.peer", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.remoteAddr === "string" &&
    v.remoteAddr.length > 0,
  help: "BGP passwords are stored only inside the Engine and are never returned to the dashboard.",
  // The config compose carries network-scope objects only; a BGP
  // session is a routing-protocol object owned by the FRR surface
  // (/api/v1/frr/apply + confirm — the same transactional channel the
  // A/B adjacency campaign used). The direct channel composes the
  // typed session and drives the two-step FRR transaction.
  direct: {
    run: async (mode, _id, value, client) => {
      const v = value as {
        displayName?: string;
        remoteAddr?: string;
        remoteAs?: number;
        localAs?: number;
        password?: string;
        enabled?: boolean;
      };
      // The FRR apply channel serializes the body as a FULL candidate —
      // a form-only body REPLACES the whole BGP section and drops every
      // other configured neighbor (independent witness:
      // bgp-edit-preserve, REPORT finding 4: a two-neighbor config
      // reduced to the edited one, then confirmed). The binding now
      // reads the authoritative current FRR config first and merges the
      // edited neighbor into it: a single edit never substitutes the
      // section from defaults and never touches the stored policy or
      // the non-BGP sections (OSPF/VRF/BFD/...).
      type Neighbor = Record<string, unknown>;
      type BGPSession = Record<string, unknown> & { neighbors?: Neighbor[] };
      type FRRConfig = {
        daemons?: string[];
        bgp?: BGPSession[];
      } & Record<string, unknown>;
      const readCurrent = async (): Promise<FRRConfig | null> => {
        const cur = await client.fetch<unknown>(
          APIClient.ENDPOINTS.frr,
          null,
          {},
        );
        if (!cur.ok) return null;
        // The status document carries the authoritative current config
        // in the additive `config` field (the agent's transaction
        // snapshot). A config WITHOUT a bgp section is still a real
        // config (OSPF-only boxes): missing bgp reads as [] — the
        // other sections survive every merge (independent witness:
        // outputs/codex-handoff-22a35fe/bgp-operations.test.ts).
        const doc = (cur.data ?? {}) as { config?: FRRConfig };
        const cfg = doc.config;
        if (!cfg) return null;
        return cfg as FRRConfig;
      };
      // Merge the FORM fields over the stored neighbor: the form never
      // sees protocol-specific fields the operator did not touch
      // (interface, and any other stored attribute) — a rename must not
      // reset them (independent witness: bgp-operations "renaming one
      // peer preserves its existing interface").
      const neighborFromForm = (storedNeighbor?: Neighbor): Neighbor => ({
        ...(storedNeighbor ?? {}),
        address: v.remoteAddr || "",
        remoteAS: typeof v.remoteAs === "number" ? v.remoteAs : 64512,
        ...(v.password ? { password: v.password } : {}),
        description: v.displayName || "",
        enabled: v.enabled ?? true,
      });
      // APPLY ONLY through the shared driver: the confirmation stays a
      // deliberate operator step (see driveFRRApply above).
      const driveTransaction = (body: Record<string, unknown>) =>
        driveFRRApply(client, body);

      if (mode === "delete") {
        // Withdraw ONE neighbor from the EDITED section only: the same
        // address may legitimately exist in another session, and a
        // cross-section strip would withdraw a neighbor the operator
        // did not select (independent witness: bgp-operations
        // "withdraw keeps the neighbor of the same address in the
        // other session"). The section selector is the form's display
        // name, with the single-section fallback for one-section
        // boxes.
        if (!v.remoteAddr) {
          return {
            ok: false as const,
            reason: "failed" as const,
            message:
              "BGP neighbor delete needs the neighbor address to withdraw exactly one session",
          };
        }
        const stored = await readCurrent();
        if (!stored) {
          return {
            ok: false as const,
            reason: "failed" as const,
            message:
              "the current FRR config is unavailable — refusing to build a replacement candidate",
          };
        }
        const sections = stored.bgp ?? [];
        const target =
          sections.find((s) => String(s["name"]) === (v.displayName || "")) ??
          (sections.length === 1 ? sections[0] : undefined);
        if (!target) {
          return {
            ok: false as const,
            reason: "failed" as const,
            message:
              "the neighbor's session was not found in the current config",
          };
        }
        const nextSections = sections.map((s) =>
          s === target
            ? {
                ...s,
                neighbors: (s.neighbors ?? []).filter(
                  (n) => String(n["address"]) !== v.remoteAddr,
                ),
              }
            : s,
        );
        return driveTransaction({
          ...stored,
          bgp: nextSections,
          reason: "BGP neighbor withdraw",
        });
      }

      const localAS = typeof v.localAs === "number" ? v.localAs : 64512;
      // EVERY mode reads the authoritative config first: a create on an
      // unreadable config would write a defaults-only candidate and
      // erase the OSPF/VRF sections (independent witness:
      // bgp-operations "create refuses when current configuration
      // cannot be read").
      const stored = await readCurrent();
      if (!stored) {
        return {
          ok: false as const,
          reason: "failed" as const,
          message:
            "the current FRR config is unavailable — refusing to build a replacement candidate",
        };
      }
      const sections = stored.bgp ?? [];
      const match =
        sections.find((s) => String(s["name"]) === (v.displayName || "")) ??
        (sections.length === 1 ? sections[0] : undefined) ??
        sections.find((s) => Number(s["localAS"]) === localAS);
      let session: BGPSession;
      let body: Record<string, unknown>;
      if (match) {
        // Merge into the stored section: replace the neighbor by
        // address (form fields over the stored record) or append.
        // Everything else stays as stored — name, routerID,
        // ipv4Unicast, ebgpPolicyNo, other neighbors.
        const neighbors = [...(match.neighbors ?? [])];
        const idx = neighbors.findIndex(
          (n) => String(n["address"]) === (v.remoteAddr || ""),
        );
        if (idx >= 0) neighbors[idx] = neighborFromForm(neighbors[idx]);
        else neighbors.push(neighborFromForm());
        session = {
          ...match,
          localAS: Number(match["localAS"] ?? localAS),
          neighbors,
        };
        body = {
          ...stored,
          bgp: [...sections.filter((s) => s !== match), session],
          reason: "BGP peer editor apply",
        };
      } else {
        // A first peer on an already-configured box (possibly
        // OSPF-only): the stored non-BGP sections ride verbatim; the
        // new section comes from the form (that IS the operator's
        // create intent).
        session = {
          name: v.displayName || "bgp-peer",
          localAS,
          routerID: "",
          ipv4Unicast: true,
          ebgpPolicyNo: true,
          neighbors: [neighborFromForm()],
        };
        body = {
          ...stored,
          bgp: [...sections, session],
          reason: "BGP peer editor apply",
        };
      }
      return driveTransaction(body);
    },
  },
});

// driveFRRApply: the shared two-step FRR transaction (apply → confirm)
// for the routing-protocol editors. The channel serializes the body as
// a FULL candidate — callers merge their edit into the authoritative
// config BEFORE calling this.
async function driveFRRApply(
  client: APIClient,
  body: Record<string, unknown>,
): Promise<
  | { ok: true; data: unknown; age: 0 }
  | { ok: false; reason: "failed"; message: string; status?: number }
> {
  // APPLY ONLY: the confirmation stays a separate, deliberate operator
  // action with an available Rollback and the timeout — the editor
  // auto-confirming its own apply took the deliberate step away (live
  // witness: bgp-operations "apply leaves the transaction for an
  // explicit operator confirmation", REPORT finding 3). The returned
  // transaction rides the page's pending/confirm/rollback affordances.
  const apply = await client.fetch<unknown>(
    APIClient.ENDPOINTS.frrApply,
    null,
    { method: "POST", body: body as unknown as Record<string, unknown> },
  );
  if (!apply.ok) {
    return {
      ok: false,
      reason: "failed",
      message: apply.message || "FRR apply refused",
      status: apply.status,
    };
  }
  const parsed = (apply.data ?? {}) as { transaction?: { id?: string } };
  const tx = parsed.transaction?.id;
  if (!tx) {
    return {
      ok: false,
      reason: "failed",
      message: "FRR apply returned no transaction id",
    };
  }
  return { ok: true, data: { transaction: parsed.transaction }, age: 0 };
}

/* — route.map — P034 "Route Filters / Redistribution". The stanza now
 * lives in the FRR domain model (frr.Config routeMaps) and commits
 * through the FRR transactional channel like bgp.peer: the binding
 * reads the authoritative current config and merges the edited stanza
 * by (name, seq). The OLD state bound StaticRouteForm (a static-route
 * form: destination/gateway) and sent route.map through the config
 * compose, which the model refused — an editor promising edits that
 * could never land (REPORT finding 6). */
// The P034 rows are observer-backed: observed = {line, source} where
// line is the rendered FRR stanza. The edit dialog must seed from the
// PARSED line, not the raw observed payload (whose shape the form
// fields do not share).
function parseRouteMapLine(line: string): {
  displayName: string;
  action: string;
  seq: number;
  matchPrefixList: string;
  set: string;
} | null {
  const m = /^route-map\s+(\S+)\s+(permit|deny)\s+(\d+)$/.exec(line.trim());
  if (!m) return null;
  return {
    displayName: m[1],
    action: m[2],
    seq: Number(m[3]),
    matchPrefixList: "",
    set: "",
  };
}

const routeMapBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createRouteMap,
  editTitle: (b) => b.intent.editRouteMap,
  deleteTitle: (b) => b.intent.deleteRouteMap,
  Form: RouteMapForm,
  initial: {
    displayName: "",
    action: "permit",
    seq: 10,
    matchPrefixList: "",
    set: "",
  },
  intentForCreate: (v) => ({ objects: [{ kind: "route.map", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "route.map", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "route.map", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    (v.action === "permit" || v.action === "deny") &&
    typeof v.seq === "number" &&
    v.seq >= 1 &&
    v.seq <= 65535 &&
    typeof v.matchPrefixList === "string" &&
    v.matchPrefixList.length > 0,
  help: "Route-map stanzas commit through the FRR transactional channel (apply → confirm); other stanzas and the rest of the routing config are preserved.",
  direct: {
    run: async (mode, id, value, client) => {
      const v = value as {
        displayName?: string;
        action?: string;
        seq?: number;
        matchPrefixList?: string;
        set?: string;
      };
      // The row id comes in TWO shapes: the editor's canonical
      // "name/seq" AND the LinuxObjectsHost observer's shortHash —
      // sha256("route-map <name> <action> <seq>"), first 16 hex (the
      // readback rows carry it; REPORT finding 4: the editor parsed
      // the hashed id as name/seq and every page-row edit answered
      // "already exists"/"not found"). Both resolve the stored stanza.
      const idName = id.includes("/") ? id.slice(0, id.indexOf("/")) : "";
      const idSeq = id.includes("/")
        ? Number(id.slice(id.indexOf("/") + 1))
        : NaN;
      const idIsHash = /^[0-9a-f]{16}$/.test(id);
      const stanzaHash = async (
        r: Record<string, unknown>,
      ): Promise<string> => {
        const line = `route-map ${String(r["name"])} ${String(r["action"])} ${Number(r["seq"])}`;
        const raw = await crypto.subtle.digest(
          "SHA-256",
          new TextEncoder().encode(line),
        );
        return Array.from(new Uint8Array(raw))
          .map((b) => b.toString(16).padStart(2, "0"))
          .join("")
          .slice(0, 16);
      };
      type RouteMap = Record<string, unknown>;
      type FRRConfig = { daemons?: string[]; routeMaps?: RouteMap[] } & Record<
        string,
        unknown
      >;
      const cur = await client.fetch<unknown>(
        APIClient.ENDPOINTS.frr,
        null,
        {},
      );
      if (!cur.ok) {
        return {
          ok: false as const,
          reason: "failed" as const,
          message:
            "the current FRR config is unavailable — refusing to build a replacement candidate",
        };
      }
      const doc = (cur.data ?? {}) as { config?: FRRConfig };
      const stored = doc.config;
      if (!stored) {
        return {
          ok: false as const,
          reason: "failed" as const,
          message:
            "the current FRR config is unavailable — refusing to build a replacement candidate",
        };
      }
      const stanzaFromForm = (storedStanza?: RouteMap): RouteMap => {
        // The observer's header line carries no match/set clauses; on
        // edit, blanks inherit the stored stanza so a seq/action change
        // never silently strips the clauses (the P034 observer rows
        // seed the form from the line only).
        const base = storedStanza ?? {};
        return {
          name: v.displayName || String(base["name"] ?? ""),
          action: v.action === "deny" ? "deny" : "permit",
          seq: typeof v.seq === "number" ? v.seq : Number(base["seq"] ?? 10),
          matchPrefixList:
            v.matchPrefixList || String(base["matchPrefixList"] ?? ""),
          ...(v.set
            ? { set: v.set }
            : { ...(base["set"] ? { set: String(base["set"]) } : {}) }),
        };
      };
      const stanzas = [...(stored.routeMaps ?? [])];
      let hashTarget: RouteMap | undefined;
      if (idIsHash) {
        for (const r of stanzas) {
          if ((await stanzaHash(r)) === id) {
            hashTarget = r;
            break;
          }
        }
        if (!hashTarget) {
          return {
            ok: false as const,
            reason: "failed" as const,
            message: "route-map stanza not found in the current config",
          };
        }
      }
      const matchStored = (r: RouteMap) =>
        hashTarget != null
          ? r === hashTarget
          : idName !== "" &&
            String(r["name"]) === idName &&
            Number(r["seq"]) === idSeq;
      const formName = v.displayName || "";
      const formSeq = typeof v.seq === "number" ? v.seq : 10;
      if (mode === "delete") {
        const kept = stanzas.filter((r) => !matchStored(r));
        if (kept.length === stanzas.length) {
          return {
            ok: false as const,
            reason: "failed" as const,
            message: "route-map stanza not found in the current config",
          };
        }
        return driveFRRApply(client, {
          ...stored,
          routeMaps: kept,
          reason: "route-map withdraw",
        });
      }
      // create/edit: refuse a duplicate (name,seq) the form would collide
      // with — unless it is exactly the stanza being edited.
      const clash = stanzas.find(
        (r) =>
          String(r["name"]) === formName &&
          Number(r["seq"]) === formSeq &&
          !matchStored(r),
      );
      if (clash) {
        return {
          ok: false as const,
          reason: "failed" as const,
          message: `route-map ${formName}/${formSeq} already exists`,
        };
      }
      const idx = stanzas.findIndex(matchStored);
      if (idx >= 0) stanzas[idx] = stanzaFromForm(stanzas[idx]);
      else stanzas.push(stanzaFromForm());
      return driveFRRApply(client, {
        ...stored,
        routeMaps: stanzas,
        reason: "route-map editor apply",
      });
    },
  },
});
// The P034 rows are observer-backed: initial = {line, source} where
// line is the FRR stanza header ("route-map NAME action SEQ"). The
// generic EditForm would seed empty fields from that shape and an edit
// would drop the stanza identity — parse the line into the form seed.
routeMapBinding.EditForm = ({ initial, onChange }) => {
  const raw = (initial ?? {}) as {
    line?: string;
    displayName?: string;
    action?: string;
    seq?: number;
    matchPrefixList?: string;
    set?: string;
  };
  // Two seed shapes: the stored stanza ({displayName, action, seq, ...})
  // and the observer row ({line}). Stored fields win; the line is the
  // parsed fallback.
  const fromFields =
    typeof raw.displayName === "string" && raw.displayName.length > 0
      ? {
          displayName: raw.displayName,
          action: raw.action === "deny" ? "deny" : "permit",
          seq: typeof raw.seq === "number" ? raw.seq : 10,
          matchPrefixList: raw.matchPrefixList ?? "",
          set: raw.set ?? "",
        }
      : null;
  const parsed = parseRouteMapLine(String(raw.line ?? ""));
  const seed = fromFields ??
    parsed ?? {
      displayName: "",
      action: "permit",
      seq: 10,
      matchPrefixList: "",
      set: "",
    };
  return createElement(RouteMapForm, {
    initial: seed,
    onChange: (next) => onChange(next),
  });
};

/* — VLAN helper (network.interface kind with vlanId flag) — */
const vlanBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createVlan,
  editTitle: (b) => b.intent.editVlan,
  deleteTitle: (b) => b.intent.deleteVlan,
  Form: VlanCreateForm,
  initial: { vlanId: 0, name: "", parent: "lan", ipv4: "", ipv4Prefix: 24 },
  intentForCreate: (v) => ({
    objects: [
      {
        kind: "network.interface",
        desired: { ...(v as object), kind: "vlan" },
      },
    ],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [
      {
        kind: "network.interface",
        id,
        desired: { ...(v as object), kind: "vlan" },
        revision,
      },
    ],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.interface", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.vlanId === "number" &&
    v.vlanId >= 1 &&
    v.vlanId <= 4094 &&
    typeof v.name === "string" &&
    v.name.length > 0,
  help: "VLANs are sub-interfaces of a parent. Deleting a VLAN is destructive but is committed atomically with Safe Apply.",
});

/* — Inline forms for kinds without a per-page form module — */
import {
  Checkbox,
  Field,
  Ipv4Input,
  NumberStepper,
  TextInput,
} from "../components/forms/Fields";
import { validateHostname, validateMac } from "../components/forms/validators";

function AddressForm({
  initial,
  onChange,
}: {
  initial?: {
    address?: string;
    prefix?: number;
    iface?: string;
    interface?: string;
    enabled?: boolean;
  };
  onChange: (next: {
    address: string;
    prefix: number;
    iface: string;
    enabled: boolean;
  }) => void;
}) {
  // The stored row's desired carries `interface` (the lister's field
  // name) — the form's field is iface (the F-16 mapping).
  const v = {
    address: initial?.address ?? "",
    prefix: typeof initial?.prefix === "number" ? initial.prefix : 24,
    iface: initial?.iface ?? initial?.interface ?? "lan",
    enabled: initial?.enabled ?? true,
  };
  return (
    <div className="v1-form-grid">
      <Field label="IPv4 address" required>
        <Ipv4Input
          value={v.address}
          onChange={(address, ok) =>
            onChange({ ...v, address: ok ? address : "" })
          }
        />
      </Field>
      <Field label="Prefix length">
        <NumberStepper
          value={v.prefix}
          onChange={(prefix) => onChange({ ...v, prefix })}
          min={0}
          max={32}
        />
      </Field>
      <Field label="Interface" required>
        <TextInput
          value={v.iface}
          onChange={(iface, ok) => onChange({ ...v, iface: ok ? iface : "" })}
          validator={validateHostname}
          ariaLabel="Interface"
        />
      </Field>
      <Field label="Enabled">
        <Checkbox
          checked={v.enabled}
          onChange={(enabled) => onChange({ ...v, enabled })}
          label={v.enabled ? "Enabled" : "Disabled"}
        />
      </Field>
    </div>
  );
}

function FirewallSetForm({
  initial,
  onChange,
}: {
  initial?: { name: string; enabled: boolean; rules: string[] };
  onChange: (next: { name: string; enabled: boolean; rules: string[] }) => void;
}) {
  const v = initial ?? { name: "", enabled: true, rules: [] };
  return (
    <div className="v1-form-grid">
      <Field label="Set name" required>
        <TextInput
          value={v.name}
          onChange={(name, ok) => onChange({ ...v, name: ok ? name : "" })}
          validator={validateHostname}
          ariaLabel="Set name"
        />
      </Field>
      <Field label="Enabled">
        <Checkbox
          checked={v.enabled}
          onChange={(enabled) => onChange({ ...v, enabled })}
          label={v.enabled ? "Enabled" : "Disabled"}
        />
      </Field>
    </div>
  );
}

function LeaseForm({
  initial,
  onChange,
}: {
  initial?: {
    mac: string;
    ipv4: string;
    hostname: string;
    leaseSeconds: number;
  };
  onChange: (next: {
    mac: string;
    ipv4: string;
    hostname: string;
    leaseSeconds: number;
  }) => void;
}) {
  const v = initial ?? { mac: "", ipv4: "", hostname: "", leaseSeconds: 3600 };
  return (
    <div className="v1-form-grid">
      <Field label="MAC address" required>
        <TextInput
          value={v.mac}
          onChange={(mac, ok) =>
            onChange({ ...v, mac: ok ? mac.toLowerCase() : "" })
          }
          validator={validateMac}
          mono
          placeholder="aa:bb:cc:dd:ee:ff"
          ariaLabel="MAC address"
        />
      </Field>
      <Field label="IPv4 address" required>
        <Ipv4Input
          value={v.ipv4}
          onChange={(ipv4, ok) => onChange({ ...v, ipv4: ok ? ipv4 : "" })}
        />
      </Field>
      <Field label="Hostname">
        <TextInput
          value={v.hostname}
          onChange={(hostname, ok) =>
            onChange({ ...v, hostname: ok ? hostname : "" })
          }
          validator={validateHostname}
          ariaLabel="Hostname"
        />
      </Field>
      <Field label="Lease time (seconds)">
        <NumberStepper
          value={v.leaseSeconds}
          onChange={(leaseSeconds) => onChange({ ...v, leaseSeconds })}
          min={0}
          max={31_536_000}
        />
      </Field>
    </div>
  );
}

function XrayUserForm({
  initial,
  onChange,
}: {
  initial?: {
    displayName?: string;
    name?: string;
    serverId?: string;
    used?: number;
    quota?: number;
    enabled?: boolean;
  };
  onChange: (next: {
    displayName: string;
    serverId: string;
    used: number;
    quota?: number;
    enabled: boolean;
  }) => void;
}) {
  // The stored record carries `name` — the form's field is displayName
  // (the F-16 mapping; a missing map showed an empty name on edit).
  const v = {
    displayName: initial?.displayName ?? initial?.name ?? "",
    serverId: initial?.serverId ?? "",
    used: typeof initial?.used === "number" ? initial.used : 0,
    enabled: initial?.enabled ?? true,
  };
  return (
    <div className="v1-form-grid">
      <Field label="User name" required>
        <TextInput
          value={v.displayName}
          onChange={(displayName, ok) =>
            onChange({ ...v, displayName: ok ? displayName : "" })
          }
          validator={validateHostname}
          ariaLabel="User name"
        />
      </Field>
      <Field label="Server id" required>
        <TextInput
          value={v.serverId}
          onChange={(serverId, ok) =>
            onChange({ ...v, serverId: ok ? serverId : "" })
          }
          validator={validateHostname}
          ariaLabel="Server id"
        />
      </Field>
      <Field label="Used (bytes)">
        <NumberStepper
          value={v.used}
          onChange={(used) => onChange({ ...v, used })}
          min={0}
          max={10_000_000_000_000}
        />
      </Field>
      <Field label="Enabled">
        <Checkbox
          checked={v.enabled}
          onChange={(enabled) => onChange({ ...v, enabled })}
          label={v.enabled ? "Enabled" : "Disabled"}
        />
      </Field>
    </div>
  );
}

function OspfAreaForm({
  initial,
  onChange,
}: {
  initial?: { displayName: string; areaId: string; enabled: boolean };
  onChange: (next: {
    displayName: string;
    areaId: string;
    enabled: boolean;
  }) => void;
}) {
  const v = initial ?? { displayName: "", areaId: "0.0.0.0", enabled: true };
  return (
    <div className="v1-form-grid">
      <Field label="Name" required>
        <TextInput
          value={v.displayName}
          onChange={(displayName, ok) =>
            onChange({ ...v, displayName: ok ? displayName : "" })
          }
          validator={validateHostname}
          ariaLabel="Name"
        />
      </Field>
      <Field label="Area id" required>
        <TextInput
          value={v.areaId}
          onChange={(areaId, ok) =>
            onChange({ ...v, areaId: ok ? areaId : "" })
          }
          mono
          ariaLabel="Area id"
          placeholder="0.0.0.0"
        />
      </Field>
      <Field label="Enabled">
        <Checkbox
          checked={v.enabled}
          onChange={(enabled) => onChange({ ...v, enabled })}
          label={v.enabled ? "Enabled" : "Disabled"}
        />
      </Field>
    </div>
  );
}

function IsisAreaForm({
  initial,
  onChange,
}: {
  initial?: { displayName: string; net: string; enabled: boolean };
  onChange: (next: {
    displayName: string;
    net: string;
    enabled: boolean;
  }) => void;
}) {
  const v = initial ?? {
    displayName: "",
    net: "49.0001.0000.0000.0000.00",
    enabled: true,
  };
  return (
    <div className="v1-form-grid">
      <Field label="Name" required>
        <TextInput
          value={v.displayName}
          onChange={(displayName, ok) =>
            onChange({ ...v, displayName: ok ? displayName : "" })
          }
          validator={validateHostname}
          ariaLabel="Name"
        />
      </Field>
      <Field label="NET" required>
        <TextInput
          value={v.net}
          onChange={(net, ok) => onChange({ ...v, net: ok ? net : "" })}
          mono
          ariaLabel="NET"
          placeholder="49.0001.0000.0000.0000.00"
        />
      </Field>
      <Field label="Enabled">
        <Checkbox
          checked={v.enabled}
          onChange={(enabled) => onChange({ ...v, enabled })}
          label={v.enabled ? "Enabled" : "Disabled"}
        />
      </Field>
    </div>
  );
}

/* — Inline-form-backed bindings — */
const addressBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createAddress,
  editTitle: (b) => b.intent.editAddress,
  deleteTitle: (b) => b.intent.deleteAddress,
  Form: AddressForm,
  initial: { address: "", prefix: 24, iface: "lan", enabled: true },
  intentForCreate: (v) => ({
    objects: [{ kind: "network.address", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "network.address", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.address", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.address === "string" &&
    v.address.length > 0 &&
    typeof v.iface === "string" &&
    v.iface.length > 0,
  help: "Addresses are scoped to a single interface. Removing an address is a destructive change that the Engine applies atomically with Safe Apply.",
});

const firewallSetBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createFirewallRule,
  editTitle: (b) => b.intent.editFirewallRule,
  deleteTitle: (b) => b.intent.deleteFirewallRule,
  Form: FirewallSetForm,
  initial: { name: "", enabled: true, rules: [] },
  intentForCreate: (v) => ({
    objects: [{ kind: "network.firewall.set", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "network.firewall.set", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.firewall.set", id, desired: null, revision }],
  }),
  validate: (v) => typeof v.name === "string" && v.name.length > 0,
});

const leaseBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createAddress,
  editTitle: (b) => b.intent.editAddress,
  deleteTitle: (b) => b.intent.deleteAddress,
  Form: LeaseForm,
  initial: { mac: "", ipv4: "", hostname: "", leaseSeconds: 3600 },
  intentForCreate: (v) => ({
    objects: [{ kind: "network.lease", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "network.lease", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "network.lease", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.mac === "string" &&
    v.mac.length > 0 &&
    typeof v.ipv4 === "string" &&
    v.ipv4.length > 0,
  help: "Static DHCP reservations pin an IP to a MAC. Releases return the address to the pool.",
});

const xrayUserBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createXrayServer,
  editTitle: (b) => b.intent.editXrayServer,
  deleteTitle: (b) => b.intent.deleteXrayServer,
  Form: XrayUserForm,
  initial: { displayName: "", serverId: "", used: 0, enabled: true },
  intentForCreate: (v) => ({ objects: [{ kind: "xray.user", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "xray.user", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "xray.user", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.serverId === "string" &&
    v.serverId.length > 0,
  // The backend is the dedicated /api/v1/xray surface (full CRUD);
  // the config diff refused the kind. The edit PUT must carry the FULL
  // user (the handler upserts the whole record and Validate refuses a
  // body without the credential/UUID/password) — the stored record is
  // fetched from the server-scoped listing and merged under the form
  // changes.
  direct: {
    run: async (mode, id, value, client) => {
      const v = value as {
        displayName?: string;
        name?: string;
        serverId?: string;
        email?: string;
        enabled?: boolean;
      };
      if (mode === "delete") {
        const r = await client.xrayDeleteUser(id);
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? "xray user delete refused",
              status: r.status,
            };
      }
      // Resolve the stored record (the PUT upserts the whole user and
      // Validate requires the credential/UUID/password fields the form
      // never sees).
      let stored: Record<string, unknown> | undefined;
      if (v.serverId) {
        const list = await client.fetchXrayUsers(v.serverId);
        if (list.ok && Array.isArray(list.data)) {
          stored = (
            list.data as unknown as Array<Record<string, unknown>>
          ).find((u) => String(u["id"]) === id);
        }
      }
      const full = {
        id,
        serverId: v.serverId ?? String(stored?.["serverId"] ?? ""),
        name: v.displayName ?? v.name ?? String(stored?.["name"] ?? ""),
        email: v.email ?? String(stored?.["email"] ?? ""),
        enabled: v.enabled ?? true,
        // Credential fields ride only from the stored record — the form
        // never carries them, and an omission would fail Validate.
        ...(stored?.["uuid"] ? { uuid: stored["uuid"] } : {}),
        ...(stored?.["password"] ? { password: stored["password"] } : {}),
        ...(stored?.["credential"] ? { credential: stored["credential"] } : {}),
        ...(stored?.["flow"] ? { flow: stored["flow"] } : {}),
        ...(stored?.["expiresAt"] ? { expiresAt: stored["expiresAt"] } : {}),
        ...(stored?.["tags"] ? { tags: stored["tags"] } : {}),
      };
      if (!full.serverId || !full.name) {
        return {
          ok: false as const,
          reason: "failed" as const,
          message: "xray user requires a server id and a name",
        };
      }
      if (mode === "create") {
        const created = {
          ...full,
          id: crypto.randomUUID().replaceAll("-", ""),
        };
        const r = await client.xrayCreateUser(created);
        return r.ok
          ? { ok: true as const, data: r.data, age: 0 }
          : {
              ok: false as const,
              reason: "failed" as const,
              message: r.message ?? "xray user create refused",
              status: r.status,
            };
      }
      const r = await client.xrayUpdateUser(id, full);
      return r.ok
        ? { ok: true as const, data: r.data, age: 0 }
        : {
            ok: false as const,
            reason: "failed" as const,
            message: r.message ?? `xray user update: HTTP ${r.status}`,
            status: r.status,
          };
    },
  },
});

const ospfAreaBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createAddress,
  editTitle: (b) => b.intent.editAddress,
  deleteTitle: (b) => b.intent.deleteAddress,
  Form: OspfAreaForm,
  initial: { displayName: "", areaId: "0.0.0.0", enabled: true },
  intentForCreate: (v) => ({ objects: [{ kind: "ospf.area", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "ospf.area", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "ospf.area", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.areaId === "string" &&
    v.areaId.length > 0,
});

const isisAreaBinding: KindBinding = bind({
  createTitle: (b) => b.intent.createAddress,
  editTitle: (b) => b.intent.editAddress,
  deleteTitle: (b) => b.intent.deleteAddress,
  Form: IsisAreaForm,
  initial: { displayName: "", net: "49.0001.0000.0000.0000.00", enabled: true },
  intentForCreate: (v) => ({ objects: [{ kind: "isis.area", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "isis.area", id, desired: v, revision }],
  }),
  intentForDelete: (id, revision) => ({
    objects: [{ kind: "isis.area", id, desired: null, revision }],
  }),
  validate: (v) =>
    typeof v.displayName === "string" &&
    v.displayName.length > 0 &&
    typeof v.net === "string" &&
    v.net.length > 0,
});

/* — dns.upstreams — full replacement list (managed by the P053 editor) — */
const dnsUpstreamsBinding: KindBinding = bind({
  createTitle: (b) => b.dnsEditor?.upstreamsTitle ?? "DNS upstreams",
  editTitle: (b) => b.dnsEditor?.upstreamsTitle ?? "DNS upstreams",
  deleteTitle: (b) => b.dnsEditor?.upstreamsTitle ?? "DNS upstreams",
  Form: () => null,
  initial: { upstreams: [] },
  intentForCreate: (v) => ({
    objects: [{ kind: "dns.upstreams", desired: v }],
  }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "dns.upstreams", id, desired: v, revision }],
  }),
  intentForDelete: () => ({ objects: [] }),
  validate: (v) =>
    typeof v === "object" &&
    v !== null &&
    Array.isArray((v as { upstreams?: unknown }).upstreams),
});

/* — dns.policy — leak protection mode (managed by the P053 editor) — */
const dnsPolicyBinding: KindBinding = bind({
  createTitle: (b) => b.dnsEditor?.policyTitle ?? "DNS leak protection",
  editTitle: (b) => b.dnsEditor?.policyTitle ?? "DNS leak protection",
  deleteTitle: (b) => b.dnsEditor?.policyTitle ?? "DNS leak protection",
  Form: () => null,
  initial: { mode: "off" },
  intentForCreate: (v) => ({ objects: [{ kind: "dns.policy", desired: v }] }),
  intentForUpdate: (id, v, revision) => ({
    objects: [{ kind: "dns.policy", id, desired: v, revision }],
  }),
  intentForDelete: () => ({ objects: [] }),
  validate: (v) =>
    typeof v === "object" &&
    v !== null &&
    ["off", "redirect"].includes((v as { mode?: unknown }).mode as string),
});

/* — Master registry — */
export const BINDINGS: Record<SupportedObjectKind, KindBinding | undefined> = {
  "network.interface": interfaceBinding,
  "network.address": addressBinding,
  "network.route": routeMapBinding,
  "network.firewall.rule": firewallRuleBinding,
  "network.firewall.set": firewallSetBinding,
  "network.lease": leaseBinding,
  "wireguard.server": wireguardServerBinding,
  "wireguard.peer": wireguardPeerBinding,
  "xray.server": xrayServerBinding,
  "xray.user": xrayUserBinding,
  "xray.profile": undefined,
  "xray.subscription": undefined,
  "qos.class": qosClassBinding,
  "dns.zone": dnsZoneBinding,
  "dns.upstreams": dnsUpstreamsBinding,
  "dns.policy": dnsPolicyBinding,
  "dhcp.subnet": dhcpSubnetBinding,
  "bgp.peer": bgpPeerBinding,
  "ospf.area": ospfAreaBinding,
  "isis.area": isisAreaBinding,
  "route.map": routeMapBinding,
};

export function bindingForKind(
  kind: SupportedObjectKind,
): KindBinding | undefined {
  return BINDINGS[kind];
}

/** VLAN binding is exposed separately because VLAN pages route
 * through `network.interface` as their underlying kind. */
export const VLAN_BINDING: KindBinding = vlanBinding;
