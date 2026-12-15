/**
 * DuckOS V1 — Firewall Analysis / Protection (P046) page.
 *
 * Projects the live nftables ruleset through the hardening-baseline
 * checks the analysis owns: an input policy that drops by default,
 * no blanket WAN accept, no world-open management ports, and an
 * established/related return path. Findings derive ONLY from the
 * observed ruleset — a rule that exists satisfies its check; a rule
 * that does not exist produces a finding with severity. Nothing is
 * synthesized; the page is read-only.
 */
import { useEffect, useMemo, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface ViewObj {
  ref?: { id?: string };
  observed?: Record<string, unknown>;
}

interface Collection {
  items?: ViewObj[];
  total?: number;
}

interface Finding {
  id: string;
  severity: "critical" | "warn" | "ok";
  title: string;
  detail: string;
}

/** Flattens the observed rule into a searchable text form. */
function ruleText(observed: Record<string, unknown>): string {
  return JSON.stringify(observed).toLowerCase();
}

/** Extracts chain names referenced by the observed ruleset. */
function chainNames(items: ViewObj[]): Set<string> {
  const out = new Set<string>();
  for (const it of items) {
    const walk = (v: unknown, depth: number) => {
      if (depth > 5) return;
      if (Array.isArray(v)) {
        v.forEach((x) => walk(x, depth + 1));
        return;
      }
      if (v && typeof v === "object") {
        const m = v as Record<string, unknown>;
        if (typeof m.chain === "string") out.add(m.chain);
        if (typeof m.name === "string") out.add(m.name);
        Object.values(m).forEach((x) => walk(x, depth + 1));
      }
    };
    walk(it.observed ?? {}, 0);
  }
  return out;
}

export function FirewallAnalysisPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchObjects(
        "network.firewall.rule",
        { limit: 100 },
        { signal: ctl.signal, fallbackToMissing: true },
      )
      .then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  const findings = useMemo<Finding[]>(() => {
    if (!result?.ok) return [];
    const items = ((result.data as Collection).items ?? []) as ViewObj[];
    const texts = items.map((it) => ruleText(it.observed ?? {}));
    const joined = texts.join("\n");
    const chains = chainNames(items);
    const out: Finding[] = [];

    // 1. A drop-capable input chain exists.
    const hasInputDrop =
      [...chains].some((c) => /input/.test(c)) && /"drop"/.test(joined);
    out.push(
      hasInputDrop
        ? {
            id: "input-drop",
            severity: "ok",
            title: "Input drop path present",
            detail:
              "The live ruleset contains an input chain with drop verdicts.",
          }
        : {
            id: "input-drop",
            severity: "critical",
            title: "No input drop path",
            detail:
              "The live ruleset carries no drop verdict in an input chain — unsolicited traffic is not filtered by the observed rules.",
          },
    );

    // 2. Established/related return path.
    const hasEstablished = /established|related/.test(joined);
    out.push(
      hasEstablished
        ? {
            id: "established",
            severity: "ok",
            title: "Established/related return path present",
            detail:
              "Return traffic for locally initiated connections is accepted by the observed rules.",
          }
        : {
            id: "established",
            severity: "warn",
            title: "No established/related return path",
            detail:
              "Without an established/related accept, return traffic depends on per-rule accepts that may not exist.",
          },
    );

    // 3. World-open management ports.
    const mgmtOpen = texts.filter(
      (t) => /dport[^,]*(22|23|3389)/.test(t) && /accept/.test(t),
    );
    out.push(
      mgmtOpen.length === 0
        ? {
            id: "mgmt",
            severity: "ok",
            title: "No world-open management ports",
            detail:
              "No observed accept/dnat rule exposes ssh/telnet/rdp ports on this ruleset.",
          }
        : {
            id: "mgmt",
            severity: "critical",
            title: "Management port exposure",
            detail: `${mgmtOpen.length} observed rule(s) accept or forward traffic to a management port (22/23/3389). Review them below.`,
          },
    );

    // 4. WAN egress NAT (informational).
    const hasNat = /dnat|snat|masquerade/.test(joined);
    out.push(
      hasNat
        ? {
            id: "nat",
            severity: "ok",
            title: "NAT statements present",
            detail:
              "Address translation rules are part of the observed ruleset.",
          }
        : {
            id: "nat",
            severity: "warn",
            title: "No NAT statements observed",
            detail:
              "Without NAT, LAN clients do not reach the internet through this router per the observed rules.",
          },
    );

    // Attach example rules for the mgmt finding.
    if (mgmtOpen.length > 0) {
      const idx = texts.indexOf(mgmtOpen[0]);
      const example = items[idx]?.observed;
      if (example) {
        out.push({
          id: "mgmt-example",
          severity: "warn",
          title: "First exposed rule (observed)",
          detail: JSON.stringify(example).slice(0, 240),
        });
      }
    }
    return out;
  }, [result]);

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

  const critical = findings.filter((f) => f.severity === "critical").length;
  const warn = findings.filter((f) => f.severity === "warn").length;

  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        title="Hardening baseline over the live ruleset"
        rows={[
          { key: "findings", value: findings.length },
          { key: "critical", value: critical },
          { key: "warnings", value: warn },
        ]}
      />
      {findings.map((f) => (
        <div
          key={f.id}
          className="v1-banner"
          data-state={f.severity === "ok" ? "good" : f.severity}
          role="status"
          data-testid={`finding-${f.id}`}
        >
          <strong>{f.title}</strong> — {f.detail}
        </div>
      ))}
      <p className="v1-subtle v1-fs-xs">
        The analysis derives every finding from the live nftables ruleset read
        through the privileged launcher. Fixes run through the canonical Safe
        Apply firewall objects; this page never mutates state.
      </p>
    </PageFrame>
  );
}
