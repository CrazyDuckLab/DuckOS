import { createHash } from "node:crypto";
import { expect, it } from "vitest";
import { BINDINGS } from "../configurators/intentBuilders";
import type { APIClient } from "../api/client";
const stanza = {
  name: "TEST",
  seq: 10,
  action: "permit",
  matchPrefixList: "PL",
};
// LinuxObjectsHost.frrObjects returns shortHash(line), SHA-256 truncated to 16 hex digits.
const rowID = createHash("sha256")
  .update("route-map TEST permit 10")
  .digest("hex")
  .slice(0, 16);
for (const mode of ["edit", "delete"] as const) {
  it("uses a Linux observer row ID for route-map " + mode, async () => {
    const c = {
      fetch: async (
        _path: string,
        _schema: unknown,
        opt: { method?: string },
      ) =>
        !opt.method
          ? {
              ok: true,
              data: { config: { daemons: ["zebra"], routeMaps: [stanza] } },
            }
          : { ok: true, data: { transaction: { id: "tx" } } },
    } as unknown as APIClient;
    const res = await BINDINGS["route.map"]!.direct!.run(
      mode,
      rowID,
      { displayName: "TEST", seq: 10, action: "deny", matchPrefixList: "PL" },
      c,
    );
    expect(res.ok, JSON.stringify(res)).toBe(true);
  });
}
