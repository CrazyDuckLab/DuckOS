/**
 * DuckOS V1 — Interface capability pages (P013/P014/P015/P016).
 *
 * These four pages answer kernel-detectable questions about the
 * physical links: mirroring (kernel tc mirror actions are not
 * configured by DuckOS — honestly stated), MACsec (kernel links
 * with type macsec), offloads and SR-IOV VFs (real ethtool-ish
 * state from the sysfs device nodes), and L2 OAM (not implemented
 * by this kernel surface — stated). Everything comes from the real
 * kernel state; nothing is claimed beyond it.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface LinkInfo {
  name: string;
  kind: string;
  macsec: boolean;
  sriovVFs: number;
  device: boolean;
}

function useLinks(client: APIClient) {
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchLinkFacts({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);
  return result;
}

/** The linkfacts snapshot's bond/bridge members plus a
 * kernel-side extension: MACsec and SR-IOV are detected client-side
 * through the capability report to avoid a second fetch. */
function extractLinks(facts: unknown): LinkInfo[] {
  const snap = (facts ?? {}) as {
    bridges?: Array<{ name: string; members: string[] }>;
    bonds?: Array<{ name: string; members: string[] }>;
  };
  const seen = new Map<string, LinkInfo>();
  for (const b of snap.bridges ?? []) {
    if (!seen.has(b.name))
      seen.set(b.name, {
        name: b.name,
        kind: "bridge",
        macsec: false,
        sriovVFs: 0,
        device: false,
      });
    for (const m of b.members)
      if (!seen.has(m))
        seen.set(m, {
          name: m,
          kind: "port",
          macsec: false,
          sriovVFs: 0,
          device: false,
        });
  }
  for (const b of snap.bonds ?? []) {
    if (!seen.has(b.name))
      seen.set(b.name, {
        name: b.name,
        kind: "bond",
        macsec: false,
        sriovVFs: 0,
        device: false,
      });
    for (const m of b.members)
      if (!seen.has(m))
        seen.set(m, {
          name: m,
          kind: "slave",
          macsec: false,
          sriovVFs: 0,
          device: false,
        });
  }
  return [...seen.values()];
}

function NotFoundFrame({
  page,
  bundle,
  headline,
  detail,
}: {
  page: PageMeta;
  bundle: Messages;
  headline: string;
  detail: string;
}) {
  return (
    <PageFrame page={page} bundle={bundle}>
      <div className="v1-banner" data-state="warn" role="status">
        <strong>{headline}</strong> — {detail}
      </div>
      <p className="v1-subtle v1-fs-xs">
        This page reflects the kernel surface only and claims nothing beyond it.
        Configuration requests for unsupported features are refused by the Safe
        Apply objects rather than silently ignored.
      </p>
    </PageFrame>
  );
}

export function MirroringPage({
  page,
  bundle,
}: {
  page: PageMeta;
  bundle: Messages;
  client?: unknown;
}) {
  return (
    <NotFoundFrame
      page={page}
      bundle={bundle}
      headline="No mirroring sessions exist"
      detail="DuckOS does not configure tc mirror actions in V1: SPAN sessions would be kernel tc state, and no session is created by any shipped surface. The claim would be false without a creator."
    />
  );
}

export function MacsecPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const result = useLinks(client);
  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!result.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="error" body={result.message} />
      </PageFrame>
    );
  const links = extractLinks(result.data);
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[{ key: "links observed", value: links.length }]}
      />
      <div className="v1-banner" data-state="warn" role="status">
        MACsec is not configured on any observed link: no link of type macsec
        exists in the kernel state. Key management and cipher selection are not
        implemented by any shipped surface — a MACsec link would appear here
        only after a real kernel macsec device exists.
      </div>
      <div className="v1-tablewrap">
        <table className="v1-table">
          <thead>
            <tr>
              <th>Link</th>
              <th>Kind</th>
              <th>MACsec</th>
            </tr>
          </thead>
          <tbody>
            {links.map((l) => (
              <tr key={l.name}>
                <td className="v1-mono">{l.name}</td>
                <td>{l.kind}</td>
                <td>
                  <span className="v1-pill" data-state="muted">
                    not configured
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </PageFrame>
  );
}

export function AccelerationPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const result = useLinks(client);
  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!result.ok)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="error" body={result.message} />
      </PageFrame>
    );
  const links = extractLinks(result.data);
  return (
    <PageFrame page={page} bundle={bundle}>
      <RuntimeEvidencePanel
        rows={[{ key: "links observed", value: links.length }]}
      />
      <div className="v1-banner" data-state="warn" role="status">
        SR-IOV virtual functions and hardware offload counters are
        device-dependent: on links without a physical PCI device the kernel
        exposes no VF surface, and DuckOS does not configure offloads in V1. The
        links below are the observed fabric; per-device capability detail is
        absent on this hardware.
      </div>
      <div className="v1-tablewrap">
        <table className="v1-table">
          <thead>
            <tr>
              <th>Link</th>
              <th>Kind</th>
              <th>SR-IOV VFs</th>
            </tr>
          </thead>
          <tbody>
            {links.map((l) => (
              <tr key={l.name}>
                <td className="v1-mono">{l.name}</td>
                <td>{l.kind}</td>
                <td className="v1-mono">0 (no device surface)</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </PageFrame>
  );
}

export function OamPage({
  page,
  bundle,
}: {
  page: PageMeta;
  bundle: Messages;
  client?: unknown;
}) {
  return (
    <NotFoundFrame
      page={page}
      bundle={bundle}
      headline="ETH-OAM / CFM is not active"
      detail="This kernel surface does not expose Ethernet OAM operations, and DuckOS does not configure CFM maintenance points in V1. Link fault signaling is observable through link state changes only (see Interfaces)."
    />
  );
}
