/**
 * route-map-merge: the P034 editor's commit contract. The route.map
 * stanza lives in the FRR domain model (frr.Config routeMaps) and the
 * binding merges the edit into the authoritative config before the
 * FRR apply — other stanzas and the rest of the routing config
 * survive. The OLD state bound StaticRouteForm and sent route.map
 * through the config compose, which refused it (REPORT finding 6).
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
      neighbors: [{ address: "192.0.2.2", remoteAS: 65200 }],
    },
  ],
  routeMaps: [
    {
      name: "export-edge",
      action: "permit",
      seq: 10,
      matchPrefixList: "lan-out",
    },
    {
      name: "export-edge",
      action: "deny",
      seq: 20,
      matchPrefixList: "priv-out",
    },
  ],
};

function stubFrr() {
  const calls: Array<{
    url: string;
    method: string;
    body: Record<string, unknown> | null;
  }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      const body = init?.body
        ? (JSON.parse(String(init.body)) as Record<string, unknown>)
        : null;
      if (url.includes("/frr/apply") && method === "POST") {
        calls.push({ url, method, body });
        return new Response(JSON.stringify({ transaction: { id: "rm-tx" } }), {
          status: 200,
        });
      }
      if (url.includes("/frr/confirm") && method === "POST") {
        calls.push({ url, method, body });
        return new Response(JSON.stringify({ phase: "committed" }), {
          status: 200,
        });
      }
      calls.push({ url, method, body: null });
      return new Response(
        JSON.stringify({
          status: {},
          transaction: { wired: true },
          config: PRIOR,
        }),
        { status: 200 },
      );
    }),
  );
  return calls;
}

afterEach(() => vi.unstubAllGlobals());

describe("route.map binding merges FRR route-map stanzas", () => {
  it("an edit of one seq preserves the sibling stanza", async () => {
    const calls = stubFrr();
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["route.map"]!.direct!.run(
      "edit",
      "export-edge/10",
      {
        displayName: "export-edge",
        action: "deny",
        seq: 10,
        matchPrefixList: "lan-out",
        set: "localpref 50",
      },
      client,
    );
    expect(result.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    const rms = (apply!.body as Record<string, unknown>)["routeMaps"] as Array<
      Record<string, unknown>
    >;
    expect(rms).toHaveLength(2);
    const edited = rms.find((r) => r["seq"] === 10);
    expect(edited).toMatchObject({
      name: "export-edge",
      action: "deny",
      set: "localpref 50",
    });
    expect(rms.find((r) => r["seq"] === 20)).toMatchObject({
      matchPrefixList: "priv-out",
    });
    expect((apply!.body as Record<string, unknown>)["bgp"]).toEqual(PRIOR.bgp);
    // APPLY ONLY: no self-confirm (live witness: bgp-operations
    // "apply leaves the transaction for an explicit operator
    // confirmation").
    expect(calls.find((c) => c.url.includes("/frr/confirm"))).toBeUndefined();
  });

  it("create appends a new stanza and refuses a duplicate (name,seq)", async () => {
    const calls = stubFrr();
    const client = new APIClient({ token: "fixture", locale: "en" });
    const ok = await BINDINGS["route.map"]!.direct!.run(
      "create",
      "",
      {
        displayName: "import-edge",
        action: "permit",
        seq: 10,
        matchPrefixList: "wan-in",
      },
      client,
    );
    expect(ok.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    const rms = (apply!.body as Record<string, unknown>)["routeMaps"] as Array<
      Record<string, unknown>
    >;
    expect(rms).toHaveLength(3);
    expect(rms.find((r) => r["name"] === "import-edge")).toBeTruthy();

    const calls2 = stubFrr();
    const client2 = new APIClient({ token: "fixture", locale: "en" });
    const dup = await BINDINGS["route.map"]!.direct!.run(
      "create",
      "",
      {
        displayName: "export-edge",
        action: "permit",
        seq: 20,
        matchPrefixList: "x",
      },
      client2,
    );
    expect(dup.ok).toBe(false);
    expect(calls2.find((c) => c.url.includes("/frr/apply"))).toBeUndefined();
  });

  it("delete withdraws only the addressed stanza", async () => {
    const calls = stubFrr();
    const client = new APIClient({ token: "fixture", locale: "en" });
    const result = await BINDINGS["route.map"]!.direct!.run(
      "delete",
      "export-edge/20",
      {},
      client,
    );
    expect(result.ok).toBe(true);
    const apply = calls.find((c) => c.url.includes("/frr/apply"));
    const rms = (apply!.body as Record<string, unknown>)["routeMaps"] as Array<
      Record<string, unknown>
    >;
    expect(rms).toHaveLength(1);
    expect(rms[0]).toMatchObject({ seq: 10 });
  });
});
