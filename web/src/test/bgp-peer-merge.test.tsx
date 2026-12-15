/**
 * bgp-peer-merge: the operator-path contract for the FRR apply channel.
 * The channel serializes the body as a FULL candidate, so the bgp.peer
 * binding MUST read the authoritative current config first and merge
 * the edited neighbor into it. Ported from the independent acceptance
 * probe (outputs/codex-handoff-876b4bb/bgp-edit-preserve.test.ts,
 * REPORT finding 4: a two-neighbor config was reduced to the edited
 * neighbor and confirmed) and extended: delete-one-preserve-other,
 * create-appends, unreadable-config refusal, non-BGP sections verbatim.
 */
import { describe, expect, it, vi, afterEach } from "vitest";
import { APIClient } from "../api/client";
import { BINDINGS } from "../configurators/intentBuilders";

const PRIOR = {
  daemons: ["zebra", "bgpd"],
  bgp: [
    {
      name: "edge",
      localAS: 65100,
      routerID: "192.0.2.1",
      ipv4Unicast: true,
      ebgpPolicyNo: true,
      neighbors: [
        { address: "192.0.2.2", remoteAS: 65200, description: "edge-1" },
        { address: "192.0.2.3", remoteAS: 65300, description: "edge-2" },
      ],
    },
  ],
  ospf: [{ name: "core", routerID: "192.0.2.1" }],
};

type FetchCall = {
  url: string;
  method: string;
  body: Record<string, unknown> | null;
};

function stubFrr(prior: unknown, getOk = true) {
  const calls: FetchCall[] = [];
  const fetchMock = vi.fn(
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      const body = init?.body
        ? (JSON.parse(String(init.body)) as Record<string, unknown>)
        : null;
      if (url.includes("/frr/apply") && method === "POST") {
        calls.push({ url, method, body });
        return new Response(
          JSON.stringify({ transaction: { id: "fixture-tx-1" } }),
          { status: 200 },
        );
      }
      if (url.includes("/frr/confirm") && method === "POST") {
        calls.push({ url, method, body });
        return new Response(JSON.stringify({ phase: "committed" }), {
          status: 200,
        });
      }
      // GET /api/v1/frr — the status document with the authoritative
      // current config in the additive `config` field (the agent's
      // transaction snapshot shape).
      calls.push({ url, method, body: null });
      if (!getOk) return new Response("{}", { status: 503 });
      return new Response(
        JSON.stringify({
          status: { sessionsEstablished: 2 },
          transaction: { wired: true },
          config: prior,
        }),
        { status: 200 },
      );
    },
  );
  vi.stubGlobal("fetch", fetchMock);
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe("bgp.peer binding merges into the stored FRR config", () => {
  it("a single peer edit leaves the other configured neighbor in the full candidate", async () => {
    const calls = stubFrr(PRIOR);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["bgp.peer"]!.direct!.run(
      "edit",
      "existing-neighbor-2",
      {
        displayName: "edge",
        remoteAddr: "192.0.2.2",
        remoteAs: 65200,
        localAs: 65100,
        enabled: true,
      },
      client,
    );
    expect(result.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    expect(apply).toBeTruthy();
    const bgp = (apply!.body as Record<string, unknown>)["bgp"] as Array<
      Record<string, unknown>
    >;
    const section = bgp[0];
    const addrs = (section["neighbors"] as Array<Record<string, unknown>>).map(
      (n) => n["address"],
    );
    expect(addrs).toContain("192.0.2.2");
    // THE CONTRACT: the untouched neighbor survives the edit.
    expect(addrs).toContain("192.0.2.3");
    // The stored policy/identity fields are not substituted by defaults.
    expect(section["ebgpPolicyNo"]).toBe(true);
    expect(section["routerID"]).toBe("192.0.2.1");
    expect(section["localAS"]).toBe(65100);
    // The stored non-BGP sections ride verbatim.
    const ospf = (apply!.body as Record<string, unknown>)["ospf"];
    expect(ospf).toEqual(PRIOR.ospf);
    expect((apply!.body as Record<string, unknown>)["daemons"]).toEqual([
      "zebra",
      "bgpd",
    ]);
    // APPLY ONLY: the confirmation stays the operator's explicit
    // step — the editor never auto-confirms its own apply (live
    // witness: bgp-operations "apply leaves the transaction for an
    // explicit operator confirmation").
    expect(calls.find((c) => c.url.includes("/frr/confirm"))).toBeUndefined();
  });

  it("delete withdraws only the addressed neighbor", async () => {
    const calls = stubFrr(PRIOR);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["bgp.peer"]!.direct!.run(
      "delete",
      "existing-neighbor-2",
      {
        displayName: "edge",
        remoteAddr: "192.0.2.3",
        remoteAs: 65300,
        localAs: 65100,
      },
      client,
    );
    expect(result.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    const bgp = (apply!.body as Record<string, unknown>)["bgp"] as Array<
      Record<string, unknown>
    >;
    const addrs = (bgp[0]["neighbors"] as Array<Record<string, unknown>>).map(
      (n) => n["address"],
    );
    expect(addrs).toEqual(["192.0.2.2"]);
  });

  it("create appends the new neighbor to the stored section", async () => {
    const calls = stubFrr(PRIOR);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["bgp.peer"]!.direct!.run(
      "create",
      "",
      {
        displayName: "edge",
        remoteAddr: "192.0.2.9",
        remoteAs: 65400,
        localAs: 64512,
        enabled: true,
      },
      client,
    );
    expect(result.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    const bgp = (apply!.body as Record<string, unknown>)["bgp"] as Array<
      Record<string, unknown>
    >;
    expect(bgp).toHaveLength(1);
    const addrs = (bgp[0]["neighbors"] as Array<Record<string, unknown>>).map(
      (n) => n["address"],
    );
    expect(addrs).toEqual(["192.0.2.2", "192.0.2.3", "192.0.2.9"]);
    // The stored section's localAS wins over the form default.
    expect(bgp[0]["localAS"]).toBe(65100);
  });

  it("an edit with an unreadable current config refuses instead of inventing a candidate", async () => {
    const calls = stubFrr(PRIOR, false);
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["bgp.peer"]!.direct!.run(
      "edit",
      "existing-neighbor-2",
      {
        displayName: "edge",
        remoteAddr: "192.0.2.2",
        remoteAs: 65200,
        localAs: 65100,
        enabled: true,
      },
      client,
    );
    expect(result.ok).toBe(false);
    expect((result as { message?: string }).message).toContain(
      "refusing to build a replacement",
    );
    expect(calls.find((c) => c.url.includes("/frr/apply"))).toBeUndefined();
  });
});
