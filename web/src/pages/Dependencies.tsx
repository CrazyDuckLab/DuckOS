/**
 * DuckOS V1 — Dependencies and Ownership (P004) page.
 *
 * Renders the owner/provenance graph the objects API already
 * carries: for every listed object, its owner ref (kind/id) and the
 * dependent kind. Grouped by owner so an operator can trace which
 * generator produced what. Read-only over /api/v1/objects.
 */
import { useEffect, useMemo, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { SUPPORTED_OBJECT_KINDS } from "../api/types";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface ViewObj {
  ref?: { kind?: string; id?: string };
  displayName?: string;
  owner?: { kind?: string; id?: string; name?: string };
}

export function DependenciesPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  const [activeKind, setActiveKind] = useState<string>("network.interface");
  useEffect(() => {
    const ctl = new AbortController();
    client
      .fetchObjects(
        activeKind as never,
        { limit: 100 },
        { signal: ctl.signal, fallbackToMissing: true },
      )
      .then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, activeKind]);

  const rows = useMemo(() => {
    if (!result?.ok) return [];
    const items = ((result.data as { items?: ViewObj[] }).items ??
      []) as ViewObj[];
    return items.map((it) => ({
      id: it.ref?.id ?? it.displayName ?? "",
      name: it.displayName ?? "",
      ownerKind: it.owner?.kind ?? "",
      ownerId: it.owner?.id ?? "",
      ownerName: it.owner?.name ?? "",
    }));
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

  const owned = rows.filter((r) => r.ownerKind);
  const unowned = rows.filter((r) => !r.ownerKind);

  return (
    <PageFrame page={page} bundle={bundle}>
      <div className="v4-row" style={{ marginBottom: 8 }}>
        <select
          aria-label="Object kind"
          value={activeKind}
          onChange={(e) => setActiveKind(e.target.value)}
        >
          {SUPPORTED_OBJECT_KINDS.filter(
            (k) => k !== "dns.policy" && k !== "dns.upstreams",
          ).map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </select>
      </div>
      <RuntimeEvidencePanel
        rows={[
          { key: "objects", value: rows.length },
          { key: "with owner", value: owned.length },
          { key: "root objects", value: unowned.length },
        ]}
      />
      {rows.length === 0 ? (
        <p className="v1-mute">No objects of this kind are present.</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Object</th>
                <th>Owner kind</th>
                <th>Owner id</th>
                <th>Owner name</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.id} data-testid={`dep-${r.id}`}>
                  <td className="v1-mono v1-fs-xs">{r.id}</td>
                  <td className="v1-mono">{r.ownerKind || "— (root)"}</td>
                  <td className="v1-mono v1-fs-xs">{r.ownerId || "—"}</td>
                  <td>{r.ownerName || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        The owner ref is carried by the objects API: generated objects
        (dependency-derived entries) point at their generator, root objects own
        themselves. Read-only over the objects API.
      </p>
    </PageFrame>
  );
}
