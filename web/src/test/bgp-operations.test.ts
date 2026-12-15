import { expect, it } from "vitest";
import { BINDINGS } from "../configurators/intentBuilders";
import type { APIClient } from "../api/client";

type Neighbor = { address: string; remoteAS: number; interface?: string };
const neighbor = { address: "192.0.2.2", remoteAS: 65200, interface: "lan1" };
const cfg = {
  daemons: ["zebra", "bgpd", "ospfd"],
  ospf: [{ name: "core" }],
  bgp: [
    { name: "red", localAS: 65100, neighbors: [neighbor] },
    { name: "blue", localAS: 65101, neighbors: [{ ...neighbor }] },
  ],
};
function probe(config: unknown, ok = true) {
  const bodies: Record<string, any>[] = [];
  const writes: string[] = [];
  const client = {
    fetch: async (
      path: string,
      _schema: unknown,
      opt: { method?: string; body?: Record<string, any> },
    ) => {
      if (opt.method !== "POST") return { ok, data: { config } };
      writes.push(path);
      bodies.push(opt.body!);
      return { ok: true, data: { transaction: { id: "tx" } } };
    },
  } as unknown as APIClient;
  return { client, bodies, writes };
}
const v = {
  displayName: "red",
  remoteAddr: neighbor.address,
  remoteAs: 65200,
  localAs: 65100,
  enabled: true,
};
it("create preserves an existing OSPF-only config with omitted bgp", async () => {
  const p = probe({ daemons: cfg.daemons, ospf: cfg.ospf });
  await BINDINGS["bgp.peer"]!.direct!.run("create", "", v, p.client);
  expect(p.bodies[0]?.ospf).toEqual(cfg.ospf);
});
it("create refuses when current configuration cannot be read", async () => {
  const p = probe(undefined, false);
  await BINDINGS["bgp.peer"]!.direct!.run("create", "", v, p.client);
  expect(p.writes).toEqual([]);
});
it("renaming one peer preserves its existing interface", async () => {
  const p = probe(cfg);
  await BINDINGS["bgp.peer"]!.direct!.run("edit", "selected", v, p.client);
  const s = p.bodies[0].bgp.find((x: { name: string }) => x.name === "red");
  expect(s.neighbors[0].interface).toBe("lan1");
});
it("withdraw keeps the neighbor of the same address in the other session", async () => {
  const p = probe(cfg);
  await BINDINGS["bgp.peer"]!.direct!.run("delete", "selected", v, p.client);
  const blue = p.bodies[0].bgp.find((x: { name: string }) => x.name === "blue");
  expect(blue.neighbors.map((n: Neighbor) => n.address)).toEqual([
    neighbor.address,
  ]);
});
it("apply leaves the transaction for an explicit operator confirmation", async () => {
  const p = probe(cfg);
  await BINDINGS["bgp.peer"]!.direct!.run("edit", "selected", v, p.client);
  expect(p.writes).toEqual(["/api/v1/frr/apply"]);
});
