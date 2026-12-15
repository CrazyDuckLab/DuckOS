/**
 * DuckOS V1 — Routing protocol readback pages (P029 VRF, P033 BFD,
 * P035 RPKI, P036 MPLS/SR, P037 EVPN, P038 Multicast, P040 VRRP).
 *
 * One live observation component parameterized by the object kind:
 * the agent's Linux objects host parses the matching sections from
 * the live FRR running-config (or keepalived for VRRP) through the
 * existing frrObjects path. Honest empty states when a protocol is
 * not configured; no config models are invented here — edits for the
 * supported protocols run through the objects editor (bgp.peer,
 * ospf.area, isis.area, route.map).
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface ViewObj {
  ref?: { id?: string };
  displayName?: string;
  observed?: Record<string, unknown>;
}

export function RoutingReadbackPage({
  page,
  bundle,
  client,
  kind,
  headline,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
  kind: string;
  headline: string;
}) {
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

  const items = ((result.data as { items?: ViewObj[] }).items ??
    []) as ViewObj[];
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[{ key: "observed lines", value: items.length }]}
      />
      <div className="v1-banner" data-state="warn" role="status">
        {headline}
      </div>
      {items.length === 0 ? (
        <p className="v1-mute" data-testid={`rr-empty-${kind}`}>
          No {kind} configuration is present in the live FRR config.
        </p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>Source line</th>
              </tr>
            </thead>
            <tbody>
              {items.map((it, i) => {
                const line =
                  (it.observed as { line?: string })?.line ??
                  JSON.stringify(it.observed ?? {}).slice(0, 200);
                return (
                  <tr key={it.ref?.id ?? i} data-testid={`rr-${kind}-${i}`}>
                    <td className="v1-mono v1-fs-xs">{line}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <p className="v1-subtle v1-fs-xs">
        Live readback from the FRR running-config (vtysh) through the privileged
        agent. Config models for this protocol are not implemented — edits run
        through the supported protocol objects or remain out of scope rather
        than being invented here.
      </p>
    </PageFrame>
  );
}
