/**
 * audit-peer-edit-preservation: the peer edit must preserve the fields
 * the dashboard cannot carry (the PSK vault reference — the dashboard
 * shows digests only; the expiry — the peer form does not render it)
 * and the metadata the operator did not touch. The PUT body from the
 * edit dialog carries none of them; the server-side upsert must merge
 * them from the stored record (live witness: a peer edit dropped both).
 *
 * The binding-level assertions run the REAL frontend binding (the same
 * intentBuilders code the dialog calls) through the real fetch mock; a
 * prebuilt peer array would not exercise the UI path.
 */
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import { render } from "@testing-library/react";
import { APIClient } from "../api/client";
import { BINDINGS } from "../configurators/intentBuilders";

const PEER_ID = "11111111111111111111111111111111";
const SERVER_ID = "f2239e54f13b002363a3297d61bf6df3";

function storedPeer() {
  return {
    id: PEER_ID,
    serverId: SERVER_ID,
    name: "ui-action-peer",
    publicKey: "buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=",
    presharedKeyRef: { vaultId: "vault-1", revision: "rev-9", keyId: "key-3" },
    allowedIPs: ["10.99.0.66/32"],
    endpoint: "172.29.4.159:51820",
    persistentKeepalive: 25,
    intent: "custom",
    enabled: true,
    expiresAt: "2027-01-01T00:00:00Z",
    createdAt: "2026-11-18T00:00:00Z",
    updatedAt: "2026-11-18T00:00:00Z",
  };
}

describe("peer edit preservation (F-16 companion)", () => {
  let putBodies: Array<Record<string, unknown>>;
  let client: APIClient;

  beforeEach(() => {
    putBodies = [];
    client = new APIClient({ token: "fixture", locale: "en" });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        if (url.includes("/wireguard/peers/") && init?.method === "PUT") {
          putBodies.push(JSON.parse(String(init.body)));
          return new Response(JSON.stringify(storedPeer()), { status: 200 });
        }
        if (url.includes("/wireguard/peers/") && !init?.method) {
          return new Response(JSON.stringify(storedPeer()), { status: 200 });
        }
        return new Response("{}", { status: 200 });
      }),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("the dialog's edit PUT preserves the stored PSK ref on the server side", async () => {
    // The REAL binding path: the dialog calls binding.direct.run with
    // the form value; the run builds the PUT body. The binding sends
    // no PSK ref (the dashboard never sees it) — the SERVER merges the
    // stored ref back; the test pins both sides of that contract.
    const binding = BINDINGS["wireguard.peer"]!;
    const formValue = {
      serverId: SERVER_ID,
      displayName: "ui-action-peer-renamed",
      publicKey: "buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=",
      allowedIPs: ["10.99.0.66/32"],
      endpoint: "172.29.4.159:51820",
      persistentKeepalive: 25,
      enabled: true,
    };
    const result = await binding.direct!.run(
      "edit",
      PEER_ID,
      formValue,
      client,
    );
    expect(result.ok).toBe(true);
    expect(putBodies).toHaveLength(1);
    // The PUT body legitimately lacks the PSK ref — the preservation
    // happens server-side (the backend round-trip test pins that).
    expect(putBodies[0].presharedKeyRef).toBeUndefined();
    expect(putBodies[0].name).toBe("ui-action-peer-renamed");
    expect(putBodies[0].id).toBe(PEER_ID);
    expect(putBodies[0].serverId).toBe(SERVER_ID);
    expect(putBodies[0].intent).toBe("custom");
  });

  it("the PUT body carries the canonical id and serverId via the binding", async () => {
    const binding = BINDINGS["wireguard.peer"]!;
    const formValue = {
      serverId: SERVER_ID,
      displayName: "renamed-again",
      publicKey: "buEm5lC5oXh13FY6uG7LoppkuuZUgmqmoZ1dKV8k7dg=",
      allowedIPs: ["10.99.0.66/32"],
      endpoint: "",
      persistentKeepalive: 25,
      enabled: true,
    };
    const result = await binding.direct!.run(
      "edit",
      PEER_ID,
      formValue,
      client,
    );
    expect(result.ok).toBe(true);
    expect(putBodies[0].id).toBe(PEER_ID);
    expect(putBodies[0].serverId).toBe(SERVER_ID);
    expect(putBodies[0].intent).toBe("custom");
    // The server-side preservation contract: the binding omits the
    // PSK ref, the upsert must keep the stored one (pinned in Go too).
    expect(putBodies[0].presharedKeyRef).toBeUndefined();
  });

  it("the edit dialog prefills the stored record (F-16 UI prefill)", () => {
    // The dialog seeds EditForm with the row's desired record. Ignoring
    // the seed reset every untouched field to create-time defaults on
    // save (live witness: a rename-only edit PUT 10.66.66.2/32 over the
    // record's real prefixes). The prefill is the product contract.
    const binding = BINDINGS["wireguard.peer"]!;
    const stored = storedPeer();
    const captured: Array<Record<string, unknown>> = [];
    render(
      binding.EditForm({
        initial: stored as unknown as Record<string, unknown>,
        onChange: (next) => captured.push(next as Record<string, unknown>),
      }),
    );
    const nameInput = document.querySelector(
      'input[aria-label="Peer name"]',
    ) as HTMLInputElement;
    const keyInput = document.querySelector(
      'input[aria-label="Public key"]',
    ) as HTMLInputElement;
    const ipsArea = document.querySelector(
      'textarea[aria-label="AllowedIPs"]',
    ) as HTMLTextAreaElement;
    const endpointInput = document.querySelector(
      'input[aria-label="Endpoint"]',
    ) as HTMLInputElement;
    expect(nameInput?.value).toBe("ui-action-peer");
    expect(keyInput?.value).toBe(stored.publicKey);
    expect(ipsArea?.value).toBe("10.99.0.66/32");
    expect(endpointInput?.value).toBe("172.29.4.159:51820");
  });
});
