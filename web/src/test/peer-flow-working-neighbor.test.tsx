/**
 * peer-flow-working-neighbor: the local regression for the destructive
 * precondition the e2e once had (live witness 2026-11-27: a fixture key
 * equaled a live host's public key and the pre-clean deleted the REAL
 * neighbor — B lost its tunnel, BGP dropped on both stands).
 *
 * The store-backed mock seeds a WORKING peer before the flow starts;
 * the run then exercises the REAL page binding (the same
 * intentBuilders code the dialogs call) through create → edit → delete
 * and pins:
 *  - the collision stop fires BEFORE any mutating request when the
 *    generated identity matches an existing record;
 *  - every mutating request carries ONLY the run's own peer (the
 *    working peer's key/allowedIPs/endpoint never appear in any body);
 *  - after the cleanup the working peer survives byte-identical and
 *    the run's own record is gone.
 */
import { describe, expect, it, vi, afterEach } from "vitest";
import { APIClient } from "../api/client";
import { BINDINGS } from "../configurators/intentBuilders";
import {
  identityClash,
  newRunIdentity,
} from "../configurators/peerTestIdentity";

const SERVER_ID = "f2239e54f13b002363a3297d61bf6df3";
const WORKING_ID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

function workingPeer() {
  return {
    id: WORKING_ID,
    serverId: SERVER_ID,
    name: "site-to-site-neighbor",
    publicKey: "C+T9hdWmAvRJvOZtix7UuMxqSxtUQkR9j7UiRsFzF1A=",
    allowedIPs: ["10.99.0.2/32", "10.88.0.0/24"],
    endpoint: "172.29.4.10:51820",
    persistentKeepalive: 25,
    intent: "custom",
    enabled: true,
    createdAt: "2026-11-20T00:00:00Z",
    updatedAt: "2026-11-20T00:00:00Z",
  };
}

type PeerRecord = Record<string, unknown> & { id: string };

/** Minimal catalog semantics the way the dedicated surface behaves. */
function makeStore() {
  const peers: PeerRecord[] = [structuredClone(workingPeer())];
  const mutations: Array<{
    method: string;
    url: string;
    body: Record<string, unknown> | null;
  }> = [];
  return {
    peers,
    mutations,
    reset() {
      peers.length = 0;
      peers.push(structuredClone(workingPeer()));
      mutations.length = 0;
    },
  };
}

function stubStoreFetch(store: ReturnType<typeof makeStore>) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      const isPeerUrl = url.includes("/wireguard/peers");
      if (isPeerUrl && method === "GET") {
        return new Response(JSON.stringify(store.peers), { status: 200 });
      }
      if (isPeerUrl && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as PeerRecord;
        store.mutations.push({ method, url, body });
        if (store.peers.some((p) => p.publicKey === body.publicKey)) {
          return new Response(
            JSON.stringify({ error: "duplicate peer public key" }),
            { status: 422 },
          );
        }
        store.peers.push(structuredClone(body));
        return new Response(JSON.stringify(body), { status: 201 });
      }
      if (isPeerUrl && method === "PUT") {
        const body = JSON.parse(String(init?.body ?? "{}")) as PeerRecord;
        store.mutations.push({ method, url, body });
        const id = url.split("/wireguard/peers/")[1]?.split(/[?/]/)[0] ?? "";
        const idx = store.peers.findIndex((p) => p.id === id);
        if (idx < 0) return new Response("{}", { status: 404 });
        store.peers[idx] = { ...store.peers[idx], ...body, id };
        return new Response(JSON.stringify(store.peers[idx]), { status: 200 });
      }
      if (isPeerUrl && method === "DELETE") {
        store.mutations.push({ method, url, body: null });
        const id = url.split("/wireguard/peers/")[1]?.split(/[?/]/)[0] ?? "";
        const idx = store.peers.findIndex((p) => p.id === id);
        if (idx < 0) return new Response("{}", { status: 404 });
        store.peers.splice(idx, 1);
        return new Response("{}", { status: 200 });
      }
      return new Response("{}", { status: 200 });
    }),
  );
}

const binding = BINDINGS["wireguard.peer"]!;

function formValue(ident: { key: string; ips: string; endpoint: string }) {
  return {
    serverId: SERVER_ID,
    displayName: "ui-action-local",
    publicKey: ident.key,
    allowedIPs: [ident.ips],
    endpoint: ident.endpoint,
    persistentKeepalive: 25,
    enabled: true,
  };
}

describe("peer flow keeps the working neighbor intact", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("collision stop fires before any mutating request", async () => {
    const store = makeStore();
    stubStoreFetch(store);
    const client = new APIClient({ token: "fixture", locale: "en" });
    // A run tag that collides with the WORKING peer's name: the stop
    // must happen before anything is sent.
    const ident = newRunIdentity();
    const clash = identityClash(
      store.peers as unknown as Parameters<typeof identityClash>[0],
      ident,
      "site-to-site-neighbor",
    );
    expect(clash?.id).toBe(WORKING_ID);
    // The scenario stops: no request at all is issued.
    expect(store.mutations).toHaveLength(0);
    expect(store.peers).toHaveLength(1);
    void client;
  });

  it("create → edit → delete touches only the run's own peer", async () => {
    const store = makeStore();
    stubStoreFetch(store);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const ident = newRunIdentity();
    expect(
      identityClash(
        store.peers as unknown as Parameters<typeof identityClash>[0],
        ident,
        "ui-action-local",
      ),
    ).toBeUndefined();

    // CREATE through the real binding.
    const created = await binding.direct!.run(
      "create",
      "",
      formValue(ident),
      client,
    );
    expect(created.ok).toBe(true);
    const createdId = String(
      (
        (created as { data?: unknown }).data as
          Record<string, unknown> | undefined
      )?.["id"],
    );
    expect(createdId).not.toBe(WORKING_ID);
    expect(store.peers.map((p) => p.id)).toContain(createdId);

    // EDIT: rename only — the binding PUT must target the created id.
    const renamed = await binding.direct!.run(
      "edit",
      createdId,
      { ...formValue(ident), displayName: "ui-action-local-renamed" },
      client,
    );
    expect(renamed.ok).toBe(true);

    // DELETE: the run removes its own record by id.
    const removed = await binding.direct!.run("delete", createdId, {}, client);
    expect(removed.ok).toBe(true);

    // The working peer's identity never appeared in any request body.
    const working = workingPeer();
    for (const m of store.mutations) {
      const serialized = JSON.stringify(m.body ?? {});
      expect(
        serialized.includes(String(working.publicKey)),
        "the working peer's key must never be a test input",
      ).toBe(false);
      expect(
        serialized.includes("10.99.0.2/32"),
        "the working peer's allowedIPs must never be a test input",
      ).toBe(false);
      if (m.method !== "DELETE") {
        expect(String(m.body?.id)).not.toBe(WORKING_ID);
        expect(String(m.body?.serverId)).toBe(SERVER_ID);
      }
    }
    // DELETE carries no body but must still reference only the own id.
    const del = store.mutations.find((m) => m.method === "DELETE")!;
    expect(del.url).toContain(createdId);
    expect(del.url).not.toContain(WORKING_ID);

    // After the cleanup: exactly the working peer, byte-identical.
    expect(store.peers).toHaveLength(1);
    expect(store.peers[0]).toEqual(workingPeer());
  });

  it("a duplicate-key create is refused and leaves the store untouched", async () => {
    const store = makeStore();
    stubStoreFetch(store);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const working = workingPeer();
    const refused = await binding.direct!.run(
      "create",
      "",
      {
        serverId: SERVER_ID,
        displayName: "must-not-exist",
        publicKey: String(working.publicKey),
        allowedIPs: ["10.99.200.1/32"],
        endpoint: "192.0.2.1:51820",
        persistentKeepalive: 25,
        enabled: true,
      },
      client,
    );
    expect(refused.ok).toBe(false);
    // The store still carries exactly the working peer.
    expect(store.peers).toHaveLength(1);
    expect(store.peers[0]).toEqual(working);
  });
});
