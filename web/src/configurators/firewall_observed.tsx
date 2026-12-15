/**
 * DuckOS V1 — Firewall observation pages over the live nftables
 * readback (P041 Access Policies, P043 NAT / Published Services,
 * P044 Firewall Objects / Feeds).
 *
 * The kinds network.firewall.rule / network.firewall.set are served
 * by the agent's Linux objects host: the REAL ruleset, read through
 * the privileged duck-nft-launcher. These pages project that
 * observed state — per rule the chain, hook/comment and expression
 * summary; NAT (P043) filters the projection to rules carrying
 * dnat / snat / masquerade statements. Nothing here mutates state:
 * editing flows through the canonical Safe Apply objects.
 */
import { useEffect, useMemo, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface ViewObj {
  ref?: { kind?: string; id?: string };
  displayName?: string;
  observed?: Record<string, unknown>;
  availability?: string;
  supportedActions?: string[];
}

interface Collection {
  snapshotId?: string;
  total?: number;
  complete?: boolean;
  items?: ViewObj[];
}

/** Flattens the nftables rule object into a bounded expression
 * summary: the chain name, the hook when present, and a compact
 * rendering of the statements. */
function summarizeRule(observed: Record<string, unknown>): {
  chain: string;
  detail: string;
  nat: string;
} {
  const family = typeof observed.family === "string" ? observed.family : "ip";
  let chain = family;
  const exprs: string[] = [];
  const walk = (v: unknown, depth: number) => {
    if (depth > 6) return;
    if (Array.isArray(v)) {
      v.forEach((x) => walk(x, depth + 1));
      return;
    }
    if (v && typeof v === "object") {
      const m = v as Record<string, unknown>;
      if (typeof m.chain === "string") chain = m.chain;
      if (typeof m.match === "string") exprs.push(m.match);
      for (const key of ["dnat", "snat", "masquerade", "redirect"]) {
        if (key in m) {
          const target =
            typeof m[key] === "object"
              ? JSON.stringify(m[key])
              : String(m[key] ?? "");
          exprs.push(`${key}${target && target !== "{}" ? " " + target : ""}`);
        }
      }
      Object.values(m).forEach((x) => walk(x, depth + 1));
    }
  };
  walk(observed, 0);
  let nat = "";
  for (const e of exprs) {
    if (/\b(dnat|snat|masquerade|redirect)\b/.test(e)) {
      nat = e;
      break;
    }
  }
  const seen = new Set(exprs.map((e) => e.toLowerCase()));
  void seen;
  return {
    chain,
    detail:
      exprs.length > 0
        ? exprs.slice(0, 4).join("; ")
        : JSON.stringify(observed).slice(0, 160),
    nat,
  };
}

function useFirewallObjects(client: APIClient, kind: string) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchObjects(
        kind as never,
        { limit: 100 },
        { signal: ctl.signal, fallbackToMissing: true },
      )
      .then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, kind]);
  return result;
}

function objectsOf(result: FetchResult<unknown> | null): {
  items: ViewObj[];
  total: number;
  snapshot: string;
} {
  const data = (result?.ok ? result.data : null) as Collection | null;
  const items = data?.items ?? [];
  return {
    items,
    total: data?.total ?? items.length,
    snapshot: data?.snapshotId ?? "",
  };
}

function ObjectsTable({
  items,
  natOnly,
}: {
  items: ViewObj[];
  natOnly: boolean;
}) {
  const rows = useMemo(() => {
    const out = items.map((it) => {
      const s = summarizeRule(it.observed ?? {});
      return {
        id: it.ref?.id ?? it.displayName ?? "",
        name: it.displayName ?? "",
        ...s,
      };
    });
    return natOnly ? out.filter((r) => r.nat !== "") : out;
  }, [items, natOnly]);
  if (rows.length === 0) {
    return (
      <p className="v1-mute" data-testid="fw-empty">
        {natOnly
          ? "No NAT statements observed in the live ruleset."
          : "The live ruleset carries no objects of this kind."}
      </p>
    );
  }
  return (
    <div className="v1-tablewrap">
      <table className="v1-table">
        <thead>
          <tr>
            <th>Object</th>
            <th>Chain</th>
            {natOnly ? <th>NAT statement</th> : <th>Hook</th>}
            <th>Observed content</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={r.id || i} data-testid={`fw-row-${i}`}>
              <td className="v1-mono v1-fs-xs">{r.id}</td>
              <td className="v1-mono">{r.chain}</td>
              <td className="v1-mono">{natOnly ? r.nat : "—"}</td>
              <td className="v1-mono v1-fs-xs">{r.detail}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function FirewallObjectsPage({
  page,
  bundle,
  client,
  kind,
  natOnly = false,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
  kind: "network.firewall.rule" | "network.firewall.set";
  natOnly?: boolean;
}) {
  const result = useFirewallObjects(client, kind);
  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!result.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel
          state={result.reason === "missing" ? "missing-contract" : "error"}
          body={result.message}
        />
      </PageFrame>
    );
  const { items, total, snapshot } = objectsOf(result);
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "observed objects", value: items.length },
          { key: "table total", value: total },
        ]}
      />
      <ObjectsTable items={items} natOnly={natOnly} />
      <p className="v1-subtle v1-fs-xs">
        Live projection of the kernel ruleset through the privileged nft
        launcher{snapshot ? ` (snapshot ${snapshot.slice(0, 12)})` : ""}.
        Changes run through the canonical Safe Apply objects; this view is
        read-only and never invents entries.
      </p>
    </PageFrame>
  );
}
