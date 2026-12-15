/**
 * The live DNS-run admission contract (REPORT finding 6): a run owns
 * EXACTLY its own transaction and its own uniquely-named records. A
 * pending transaction from another operator is never resolved by the
 * test — the run refuses BEFORE any effect. Unique per-run names make
 * collisions with pre-existing records impossible, so a leftover of a
 * crashed run can never alias the observations.
 */
export type DnsRunAdmission =
  { admitted: true } | { admitted: false; reason: string };

export function admitDnsRun(state: {
  pendingId?: string | null;
  committedRecords: Array<{ name: string }>;
  runNames: string[];
}): DnsRunAdmission {
  if (state.pendingId) {
    return {
      admitted: false,
      reason:
        "another Safe Apply transaction is pending — the run refuses before any effect instead of resolving someone else's transaction",
    };
  }
  const clash = state.committedRecords.filter((r) =>
    state.runNames.includes(r.name),
  );
  if (clash.length > 0) {
    return {
      admitted: false,
      reason: `the run's unique names are already committed (${clash
        .map((r) => r.name)
        .join(", ")}) — a same-name run happened; refuse instead of aliasing`,
    };
  }
  return { admitted: true };
}
