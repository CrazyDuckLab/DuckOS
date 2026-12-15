/**
 * audit-edit-prefill: EVERY registered binding's EditForm must seed the
 * dialog from the stored record (the F-16 prefill contract). On the
 * baseline the stateful forms started from create-time defaults: a
 * one-field edit PUT reset every untouched field (live witness: the BGP
 * / static-route / QoS / xray / VLAN dialogs; the peer edit reset
 * allowedIPs to 10.66.66.2/32 — duck-lab-a).
 *
 * Per binding the test renders the REAL EditForm with a representative
 * stored record and asserts:
 *   1. the inputs show the stored values (text, numbers, selects,
 *      flags, arrays);
 *   2. changing ONE field and submitting emits a value whose untouched
 *      fields still carry the record's values (the one-field-change
 *      contract);
 *   3. for direct-channel kinds the PUT body carries the full record
 *      with the preserved fields (asserted through the fetch mock).
 */
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { render, fireEvent } from "@testing-library/react";
import { BINDINGS, VLAN_BINDING } from "../configurators/intentBuilders";
import type { KindBinding } from "../configurators/intentBuilders";
import type { APIClient } from "../api/client";

function q(attr: string): HTMLInputElement | HTMLTextAreaElement | null {
  return document.querySelector(
    `[aria-label="${attr}"]`,
  ) as HTMLInputElement | null;
}
function qv(attr: string): string {
  const el = q(attr);
  if (!el) throw new Error(`input [aria-label="${attr}"] not rendered`);
  return el.value;
}
function checkboxValue(_text: string): boolean {
  // Each audited form carries exactly one Checkbox (`.v1-checkbox`);
  // its visible label mirrors the STATE ("Enabled"/"Disabled"), so the
  // lookup must not match on the label text.
  const el = document.querySelector(
    ".v1-checkbox input[type=checkbox]",
  ) as HTMLInputElement | null;
  if (!el) throw new Error("checkbox not rendered");
  return el.checked;
}

/** change one text field like the operator would */
function fill(attr: string, value: string) {
  const el = q(attr);
  if (!el) throw new Error(`input [aria-label="${attr}"] not rendered`);
  fireEvent.change(el, { target: { value } });
}

interface Case {
  kind: string;
  binding?: KindBinding;
  stored: Record<string, unknown>;
  /** the aria-label of the field changed for the one-field contract */
  change?: { attr: string; to: string };
  /** the field the changed value must land in on the emitted value */
  changeKey?: string;
  /** asserts the prefill of representative fields (field → expected) */
  expectPrefill: Record<string, string | boolean>;
  /** the emitted untouched fields that must carry the record's values */
  expectPreserved?: Record<string, unknown>;
  /** direct-channel: assert the PUT body */
  direct?: {
    method: string;
    urlPart: string;
    expectBody: Record<string, unknown>;
  };
  /** the changeKey lives under a different name on the wire */
  wireKey?: string;
}

const CASES: Case[] = [
  {
    kind: "bgp.peer",
    stored: {
      displayName: "edge-bgp",
      remoteAddr: "192.0.2.10",
      remoteAs: 65010,
      localAs: 65100,
      password: "bgp-secret",
      enabled: false,
    },
    change: { attr: "Peer name", to: "edge-bgp-renamed" },
    changeKey: "displayName",
    expectPrefill: {
      "Peer name": "edge-bgp",
      "Remote address": "192.0.2.10",
      "BGP password": "bgp-secret",
      enabledCheckbox: false,
    },
    expectPreserved: {
      remoteAddr: "192.0.2.10",
      remoteAs: 65010,
      localAs: 65100,
    },
  },
  {
    kind: "route.map",
    stored: {
      displayName: "export-edge",
      action: "deny",
      seq: 20,
      matchPrefixList: "priv-out",
      set: "localpref 100",
    },
    change: { attr: "Map name", to: "export-edge-renamed" },
    changeKey: "displayName",
    expectPrefill: {
      "Map name": "export-edge",
      "Match prefix list": "priv-out",
    },
    expectPreserved: {
      seq: 20,
      set: "localpref 100",
    },
  },
  {
    kind: "qos.class",
    stored: {
      displayName: "voice",
      rateKbps: 512,
      priority: 2,
      enabled: false,
    },
    change: { attr: "Class name", to: "voice-hi" },
    changeKey: "displayName",
    expectPrefill: {
      "Class name": "voice",
      enabledCheckbox: false,
    },
    expectPreserved: { rateKbps: 512, priority: 2 },
  },
  {
    kind: "xray.server",
    stored: {
      id: "srv-1",
      name: "edge-xray",
      protocol: "vmess",
      transport: "ws",
      security: "tls",
      listen: "10.0.0.5",
      port: 8443,
      enabled: false,
    },
    change: { attr: "Server name", to: "edge-xray-renamed" },
    changeKey: "displayName",
    expectPrefill: {
      "Server name": "edge-xray",
      // The listen Ipv4Input carries no explicit aria-label — the
      // component falls back to "IPv4 address" (a11y weakness recorded).
      "IPv4 address": "10.0.0.5",
    },
    expectPreserved: { protocol: "vmess", port: 8443 },
    direct: {
      method: "PUT",
      urlPart: "/xray/servers/srv-1",
      expectBody: {
        id: "srv-1",
        name: "edge-xray-renamed",
        protocol: "vmess",
        transport: "ws",
        security: "tls",
        listen: "10.0.0.5",
        port: 8443,
        enabled: false,
      },
    },
    wireKey: "name",
  },
  {
    kind: "xray.user",
    stored: {
      id: "user-1",
      serverId: "srv-1",
      name: "alice",
      email: "alice@example.test",
      uuid: "3f6fa2d4-3f39-4c1c-9c1f-0a0b0c0d0e0f",
      enabled: false,
    },
    change: { attr: "User name", to: "alice-renamed" },
    changeKey: "displayName",
    expectPrefill: {
      "User name": "alice",
    },
    expectPreserved: { serverId: "srv-1" },
    direct: {
      method: "PUT",
      urlPart: "/xray/users/user-1",
      expectBody: {
        id: "user-1",
        serverId: "srv-1",
        name: "alice-renamed",
        email: "alice@example.test",
        uuid: "3f6fa2d4-3f39-4c1c-9c1f-0a0b0c0d0e0f",
        enabled: false,
      },
    },
    wireKey: "name",
  },
  {
    kind: "dns.zone",
    stored: { name: "nas.lan", address: "10.50.0.20" },
    change: { attr: "Record address", to: "10.50.0.21" },
    changeKey: "address",
    expectPrefill: {
      "Record name": "nas.lan",
      "Record address": "10.50.0.20",
    },
    expectPreserved: { name: "nas.lan" },
  },
  {
    kind: "network.interface(VLAN)",
    binding: VLAN_BINDING,
    stored: {
      vlanId: 42,
      name: "lab-vlan42",
      parent: "lan",
      addresses: ["10.42.0.1/24"],
    },
    change: { attr: "VLAN name", to: "lab-vlan42-renamed" },
    changeKey: "name",
    expectPrefill: {
      "VLAN name": "lab-vlan42",
    },
    expectPreserved: { vlanId: 42, ipv4: "10.42.0.1", ipv4Prefix: 24 },
  },
  {
    kind: "wireguard.server",
    stored: {
      id: "srv-9",
      name: "site-wg",
      interface: "wg0",
      listenPort: 51821,
      addresses: ["10.66.66.1/24"],
      dns: ["10.50.0.1"],
      mtu: 1380,
    },
    change: { attr: "Server name", to: "site-wg-renamed" },
    changeKey: "displayName",
    expectPrefill: {
      "Server name": "site-wg",
      Interface: "wg0",
    },
    expectPreserved: { listenPort: 51821, mtu: 1380 },
  },
];

describe("edit dialogs seed from the stored record (F-16 class)", () => {
  let putBodies: Array<{ url: string; method: string; body: unknown }>;
  beforeEach(() => {
    putBodies = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const method = init?.method ?? "GET";
        putBodies.push({
          url,
          method,
          body: init?.body ? JSON.parse(String(init.body)) : null,
        });
        if (method === "GET" && url.includes("/xray/users?server=")) {
          return new Response(JSON.stringify([CASES[4].stored]), {
            status: 200,
          });
        }
        return new Response("{}", { status: 200 });
      }),
    );
  });
  afterEach(() => vi.unstubAllGlobals());

  for (const c of CASES) {
    it(`${c.kind}: the dialog prefills the stored values`, () => {
      const binding: KindBinding | undefined =
        c.binding ?? BINDINGS[c.kind as keyof typeof BINDINGS];
      expect(binding, `binding ${c.kind} must exist`).toBeTruthy();
      const captured: Array<Record<string, unknown>> = [];
      render(
        binding!.EditForm({
          initial: c.stored as unknown as Record<string, unknown>,
          onChange: (next) => captured.push(next as Record<string, unknown>),
        }),
      );
      for (const [field, want] of Object.entries(c.expectPrefill)) {
        if (field === "enabledCheckbox") {
          expect(checkboxValue("Enabled")).toBe(want as boolean);
        } else {
          expect(qv(field)).toBe(String(want));
        }
      }
      // One-field change: everything untouched must survive.
      if (c.change) {
        fill(c.change.attr, c.change.to);
        expect(captured.length, "the change must emit the value").toBe(1);
        const emitted = captured[0];
        const emittedVal = emitted[c.changeKey!];
        expect(emittedVal, "the changed field carries the new value").toBe(
          c.change.to,
        );
        for (const [k, want] of Object.entries(c.expectPreserved ?? {})) {
          expect(emitted[k], `preserved ${k}`).toEqual(want);
        }
      }
    });
  }

  it("xray.server: the edit PUT carries the full record (direct)", async () => {
    const c = CASES[3];
    const binding = BINDINGS[c.kind as keyof typeof BINDINGS]!;
    const client = {
      xrayUpdateServer: vi.fn(async () => ({
        ok: true,
        data: {},
        status: 200,
        message: "",
      })),
    } as unknown as APIClient;
    // The form emits; the direct.run PUTs the full record.
    let emitted: unknown;
    render(
      binding.EditForm({
        initial: c.stored as unknown as Record<string, unknown>,
        onChange: (next) => {
          emitted = next;
        },
      }),
    );
    fill(c.change!.attr, c.change!.to);
    const result = await binding.direct!.run("edit", "srv-1", emitted, client);
    expect(result.ok).toBe(true);
    expect(
      (client as unknown as { xrayUpdateServer: ReturnType<typeof vi.fn> })
        .xrayUpdateServer,
    ).toHaveBeenCalledWith(
      "srv-1",
      expect.objectContaining(c.direct!.expectBody),
    );
  });

  it("xray.user: the edit PUT merges the stored credential fields (direct)", async () => {
    const c = CASES[4];
    const binding = BINDINGS[c.kind as keyof typeof BINDINGS]!;
    const client = {
      fetchXrayUsers: vi.fn(async () => ({
        ok: true,
        data: [c.stored],
        status: 200,
        message: "",
      })),
      xrayUpdateUser: vi.fn(async () => ({
        ok: true,
        data: c.stored,
        status: 200,
        message: "",
      })),
    } as unknown as APIClient;
    let emitted: unknown;
    render(
      binding.EditForm({
        initial: c.stored as unknown as Record<string, unknown>,
        onChange: (next) => {
          emitted = next;
        },
      }),
    );
    fill(c.change!.attr, c.change!.to);
    const result = await binding.direct!.run("edit", "user-1", emitted, client);
    expect(result.ok).toBe(true);
    expect(
      (client as unknown as { xrayUpdateUser: ReturnType<typeof vi.fn> })
        .xrayUpdateUser,
    ).toHaveBeenCalledWith(
      "user-1",
      expect.objectContaining(c.direct!.expectBody),
    );
  });

  it("wireguard.peer: the one-field edit preserves allowedIPs/endpoint (regression pin)", () => {
    const binding = BINDINGS["wireguard.peer"]!;
    const stored = {
      id: "peer-1",
      serverId: "srv-1",
      name: "road-warrior",
      publicKey: "pqBaselineKeyBase64==",
      allowedIPs: ["10.99.0.66/32"],
      endpoint: "172.29.4.159:51820",
      persistentKeepalive: 15,
      enabled: true,
    };
    const captured: Array<Record<string, unknown>> = [];
    render(
      binding.EditForm({
        initial: stored as unknown as Record<string, unknown>,
        onChange: (next) => captured.push(next as Record<string, unknown>),
      }),
    );
    expect(qv("Peer name")).toBe("road-warrior");
    expect(qv("Public key")).toBe("pqBaselineKeyBase64==");
    expect(qv("Endpoint")).toBe("172.29.4.159:51820");
    fill("Peer name", "road-warrior-renamed");
    const emitted = captured[0] as {
      displayName: string;
      publicKey: string;
      allowedIPs: string[];
      endpoint: string;
      persistentKeepalive: number;
    };
    expect(emitted.displayName).toBe("road-warrior-renamed");
    expect(emitted.publicKey).toBe("pqBaselineKeyBase64==");
    expect(emitted.allowedIPs).toEqual(["10.99.0.66/32"]);
    expect(emitted.endpoint).toBe("172.29.4.159:51820");
    expect(emitted.persistentKeepalive).toBe(15);
  });
});
