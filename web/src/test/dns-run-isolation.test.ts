/**
 * The live-suite isolation contract (REPORT finding 6) as a local
 * fixture: a pending transaction from another operator refuses the run
 * BEFORE any effect, and unique per-run names cannot alias an existing
 * record.
 */
import { describe, expect, it } from "vitest";
import { admitDnsRun } from "../configurators/dnsRunContext";

describe("dns run admission", () => {
  it("refuses while another operator's transaction is pending", () => {
    const res = admitDnsRun({
      pendingId: "e4f2aaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      committedRecords: [{ name: "operator-record.lan" }],
      runNames: ["live-a-k2j3.lan"],
    });
    expect(res.admitted).toBe(false);
    if (!res.admitted) expect(res.reason).toContain("pending");
  });

  it("admits a clean state with unique run names", () => {
    const res = admitDnsRun({
      pendingId: null,
      committedRecords: [{ name: "operator-record.lan" }],
      runNames: ["live-a-k2j3.lan", "live-b-k2j3.lan"],
    });
    expect(res.admitted).toBe(true);
  });

  it("refuses when a same-name run already committed its records", () => {
    const res = admitDnsRun({
      pendingId: null,
      committedRecords: [{ name: "live-a-k2j3.lan" }],
      runNames: ["live-a-k2j3.lan"],
    });
    expect(res.admitted).toBe(false);
    if (!res.admitted) expect(res.reason).toContain("already committed");
  });
});
