/**
 * Per-run WireGuard test identity for peer CRUD tests (page e2e and
 * local vitest share this ONE source of truth).
 *
 * Live witness 2026-11-27: the fixture key (DUCKOS_TEST_PEER_PUBKEY)
 * equaled a live host's public key, and the key-based pre-clean deleted
 * the REAL neighbor — B lost its working peer at 23:12 and BGP dropped
 * on both stands from the same minute. The contract now:
 *  - a fresh X25519 keypair per run (never predictable, never reused);
 *  - lab-safe per-run allowedIPs (10.99.<100..199>.<1..250>/32);
 *  - endpoint metadata on TEST-NET-1 (never a real host);
 *  - a collision check BEFORE any change: any intersection with an
 *    existing record stops the scenario.
 */
import { generateKeyPairSync } from "node:crypto";

export type PeerIdentity = { key: string; ips: string; endpoint: string };

export type PeerLike = {
  id: unknown;
  name: unknown;
  publicKey: unknown;
  allowedIPs: unknown;
};

export function newRunIdentity(): PeerIdentity {
  const kp = generateKeyPairSync("x25519");
  const raw = kp.publicKey.export({ type: "spki", format: "der" }).subarray(12);
  const octet = 100 + Math.floor(Math.random() * 100); // lab-safe 100..199
  const host = 1 + Math.floor(Math.random() * 250);
  return {
    key: raw.toString("base64"),
    ips: `10.99.${octet}.${host}/32`,
    endpoint: "192.0.2.1:51820", // TEST-NET-1 metadata; never a real host
  };
}

/** The existing record this run's identity must never touch, if any. */
export function identityClash(
  before: PeerLike[],
  ident: PeerIdentity,
  runTag: string,
): PeerLike | undefined {
  return before.find(
    (p) =>
      String(p.publicKey) === ident.key ||
      String(p.name) === runTag ||
      (Array.isArray(p.allowedIPs) &&
        (p.allowedIPs as string[]).includes(ident.ips)),
  );
}
