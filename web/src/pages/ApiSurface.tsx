/**
 * DuckOS V1 — API Surface (P077) page.
 *
 * Renders the machine-readable manifest of the exposed API: routes,
 * admitted methods, auth classification and the mutation flag, plus
 * the serving schema version. Read-only by contract.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";
import { DataTable } from "../components/forms/Table";

interface Route {
  path: string;
  methods: string[];
  surface: string;
  auth: string;
  mutating?: boolean;
}

export function ApiSurfacePage({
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
    client.fetchApiSurface({ signal: ctl.signal }).then(setResult);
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
  const doc = (result.data ?? {}) as {
    schemaVersion?: string;
    routes?: Route[];
  };
  const routes = doc.routes ?? [];
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[
          { key: "routes", value: routes.length },
          { key: "schemaVersion", value: doc.schemaVersion ?? "—", mono: true },
        ]}
      />
      <DataTable
        rows={routes as unknown as Array<Record<string, unknown>>}
        rowKey={(r) => String(r.path)}
        pageSize={25}
        emptyState="The manifest is empty."
        columns={[
          {
            key: "path",
            label: "Route",
            mono: true,
            render: (r) => <strong>{String(r.path)}</strong>,
          },
          {
            key: "methods",
            label: "Methods",
            mono: true,
            render: (r) => (r.methods as string[]).join(", "),
          },
          {
            key: "surface",
            label: "Surface",
            render: (r) => String(r.surface),
          },
          { key: "auth", label: "Auth", render: (r) => String(r.auth) },
          {
            key: "mutating",
            label: "Writes",
            render: (r) =>
              r.mutating ? (
                <span className="v1-pill" data-state="warn">
                  mutating
                </span>
              ) : (
                <span className="v1-pill" data-state="muted">
                  read
                </span>
              ),
          },
        ]}
      />
      <p className="v1-subtle v1-fs-xs">
        The manifest is the server's own admission contract. "prefix" routes
        admit the whole subtree under the admission rules; node auth marks the
        xray node credential boundary.
      </p>
    </PageFrame>
  );
}
