/**
 * DuckOS V1 — Connections / Conntrack (P045) page.
 *
 * Live, read-only observation of the kernel connection table from
 * /agent/v1/conntrack: bounded real entries with protocol, endpoints,
 * state and direction; an honest unsupported banner when the module
 * is not loaded. Nothing here mutates connections.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { DataTable } from "../components/forms/Table";

interface Entry {
  protocol: string;
  srcIp: string;
  srcPort?: string;
  dstIp: string;
  dstPort?: string;
  state?: string;
  timeout?: string;
  hasReply?: boolean;
}

export function ConntrackPage({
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
    client.fetchConntrack({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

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
  const snap = (result.data ?? {}) as {
    available?: boolean;
    reason?: string;
    total?: number;
    entries?: Entry[];
  };
  const entries = snap.entries ?? [];
  return (
    <PageFrame page={page} bundle={bundle}>
      {!snap.available && (
        <div className="v1-banner" data-state="warn" role="status">
          {snap.reason || "The connection table is not available."}
        </div>
      )}
      <RuntimeEvidencePanel
        rows={[
          { key: "tracked connections", value: snap.total ?? 0 },
          { key: "shown (bounded)", value: entries.length },
        ]}
      />
      <DataTable
        rows={entries as unknown as Array<Record<string, unknown>>}
        rowKey={(_e, i) => String(i)}
        pageSize={25}
        emptyState="No tracked connections."
        columns={[
          {
            key: "protocol",
            label: "Proto",
            mono: true,
            render: (e) => String(e.protocol ?? "—"),
          },
          {
            key: "src",
            label: "Source",
            mono: true,
            render: (e) =>
              `${e.srcIp ?? "—"}${e.srcPort ? ":" + e.srcPort : ""}`,
          },
          {
            key: "dst",
            label: "Destination",
            mono: true,
            render: (e) =>
              `${e.dstIp ?? "—"}${e.dstPort ? ":" + e.dstPort : ""}`,
          },
          {
            key: "state",
            label: "State",
            render: (e) => String(e.state ?? "—"),
          },
          {
            key: "timeout",
            label: "Timeout",
            mono: true,
            render: (e) => String(e.timeout ?? "—"),
          },
          {
            key: "hasReply",
            label: "Reply",
            render: (e) => (e.hasReply ? "yes" : "unreplied"),
          },
        ]}
      />
      <p className="v1-subtle v1-fs-xs">
        Read-only kernel conntrack projection, bounded at 2000 shown entries;
        the total reflects the full table. Flushing or filtering connections is
        not exposed by this surface.
      </p>
    </PageFrame>
  );
}
