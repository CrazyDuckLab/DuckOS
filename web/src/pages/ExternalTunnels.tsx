/**
 * DuckOS V1 — Other Tunnels / NetBird (P052) page.
 *
 * Live detection of externally-managed tunnel daemons (NetBird,
 * Tailscale) and external kernel wireguard links. DuckOS does not
 * manage these daemons — the page states that and renders what is
 * actually installed and running on the host.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { useLocale } from "../i18n/useLocale";
import { v4t } from "../i18n/v4-strings";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { StatePanel } from "../components/forms/States";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Daemon {
  name: string;
  installed: boolean;
  running: boolean;
  detail?: string;
}
interface Snapshot {
  schemaVersion: 1;
  supported: boolean;
  daemons: Daemon[];
  kernelLinks: string[];
  managedByDuckOS: false;
}

function isSnapshot(input: unknown): input is Snapshot {
  const data = input as Partial<Snapshot> | null;
  return (
    data?.schemaVersion === 1 &&
    data.managedByDuckOS === false &&
    typeof data.supported === "boolean" &&
    Array.isArray(data.daemons) &&
    data.daemons.every(
      (d) =>
        typeof d?.name === "string" &&
        typeof d.installed === "boolean" &&
        typeof d.running === "boolean" &&
        (d.detail === undefined || typeof d.detail === "string"),
    ) &&
    Array.isArray(data.kernelLinks) &&
    data.kernelLinks.every((link) => typeof link === "string")
  );
}

export function ExternalTunnelsPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const locale = useLocale();
  const t = (key: string) => v4t(locale, "tunnels." + key);
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchExternalTunnels({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  if (!result)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="loading" />
      </PageFrame>
    );
  if (!result.ok || !isSnapshot(result.data))
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="error" title={t("bad")} body={t("badBody")} />
      </PageFrame>
    );
  if (!result.data.supported)
    return (
      <PageFrame page={page} bundle={bundle}>
        <StatePanel state="unsupported" />
      </PageFrame>
    );
  const { daemons, kernelLinks: links } = result.data;
  return (
    <PageFrame page={page} bundle={bundle}>
      <p className="v1-mute">{t("about")}</p>
      <RuntimeEvidencePanel
        rows={[
          {
            key: t("installedCount"),
            value: daemons.filter((d) => d.installed).length,
          },
          {
            key: t("runningCount"),
            value: daemons.filter((d) => d.running).length,
          },
          { key: t("interfaces"), value: links.length },
        ]}
      />
      <h3 style={{ margin: "18px 0 8px" }}>{t("services")}</h3>
      {daemons.length === 0 ? (
        <p className="v1-mute">{t("none")}</p>
      ) : (
        <div className="v1-tablewrap">
          <table className="v1-table">
            <thead>
              <tr>
                <th>{t("service")}</th>
                <th>{t("install")}</th>
                <th>{t("status")}</th>
                <th>{t("details")}</th>
              </tr>
            </thead>
            <tbody>
              {daemons.map((d) => (
                <tr key={d.name} data-testid={`tunnel-${d.name}`}>
                  <td className="v1-mono">
                    {d.name === "netbird"
                      ? "NetBird"
                      : d.name === "tailscale"
                        ? "Tailscale"
                        : d.name}
                  </td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={d.installed ? "good" : "muted"}
                    >
                      {d.installed ? t("installed") : t("absent")}
                    </span>
                  </td>
                  <td>
                    <span
                      className="v1-pill"
                      data-state={d.running ? "good" : "muted"}
                    >
                      {d.running ? t("running") : t("stopped")}
                    </span>
                  </td>
                  <td className="v1-mono v1-fs-xs">{d.detail ?? "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <h3 style={{ margin: "18px 0 8px" }}>{t("interfaces")}</h3>
      {links.length === 0 ? (
        <p className="v1-mute">{t("noLinks")}</p>
      ) : (
        <ul className="v1-fs-sm">
          {links.map((l) => (
            <li key={l} className="v1-mono">
              {l}
            </li>
          ))}
        </ul>
      )}
      <p className="v1-subtle v1-fs-xs">{t("foot")}</p>
    </PageFrame>
  );
}
