/**
 * P071 Hardware and Capabilities — wired to /api/v1/capabilities.
 *
 * The page renders the agent's observed capability registry. Every
 * row is a fact the backend probed; nothing is inferred from page
 * presence. Unavailable features state their reason.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { V4PageFrame } from "../components/PageFrame";
import { v4t } from "../i18n/v4-strings";
import type { Locale } from "../i18n/messages";

function useLocale(): Locale {
  if (typeof document === "undefined") return "en";
  const html = document.documentElement.getAttribute("data-locale");
  if (html === "ru" || html === "de" || html === "es" || html === "en")
    return html;
  return "en";
}
import type { PageMeta } from "../pages/registry";

type CapabilityReport = {
  schemaVersion: string;
  architecture: string;
  kernel?: string;
  ipv6: boolean;
  nftables?: {
    present: boolean;
    path?: string;
    version?: string;
    reason?: string;
  };
  binaries?: Record<string, { present: boolean; path?: string }>;
  wireless?: {
    supported: boolean;
    driver?: string;
    bands?: string;
    regDomain?: string;
    reason?: string;
  };
  cellular?: { supported: boolean; reason?: string };
  storage?: {
    path: string;
    freeBytes: number;
    totalBytes: number;
    readOnlyFs: boolean;
    unavailable?: string;
  };
  probedAt: number;
};

function formatBytes(n: number, free: string): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let value = n;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(value >= 10 || unit === 0 ? 0 : 1)} ${units[unit]} ${free}`;
}

export function CapabilitiesPage({
  page,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [result, setResult] = useState<FetchResult<unknown> | null>(null);
  useEffect(() => {
    const ctl = new AbortController();
    client.fetchCapabilities({ signal: ctl.signal }).then(setResult);
    return () => ctl.abort();
  }, [client]);

  const body = () => {
    if (!result) {
      return (
        <div className="duck-empty">
          <h3>{v4t(locale, "sys.loading")}</h3>
        </div>
      );
    }
    if (!result.ok) {
      return (
        <div className="duck-empty">
          <h3>
            {result.reason === "missing"
              ? v4t(locale, "sys.contractMissing")
              : v4t(locale, "sys.error")}
          </h3>
          <p>{result.message}</p>
        </div>
      );
    }
    const report = result.data as CapabilityReport;
    const row = (feature: string, available: boolean, detail: string) => (
      <tr key={feature}>
        <td>{feature}</td>
        <td>
          <span
            className="v4-status-pill"
            data-tone={available ? "ok" : "warn"}
          >
            {available
              ? v4t(locale, "pageCapabilities.available")
              : v4t(locale, "pageCapabilities.unavailable")}
          </span>
        </td>
        <td className="v4-mute">{detail}</td>
      </tr>
    );
    const binaries = Object.entries(report.binaries ?? {})
      .map(([name, b]) => `${name}${b.present ? ` (${b.path})` : ""}`)
      .join(", ");
    const storage = report.storage;
    const storageDetail = storage
      ? storage.unavailable
        ? storage.unavailable
        : [
            formatBytes(
              storage.freeBytes,
              v4t(locale, "pageCapabilities.storageFree"),
            ),
            storage.readOnlyFs
              ? v4t(locale, "pageCapabilities.readonlyFs")
              : "",
          ]
            .filter(Boolean)
            .join(" · ")
      : "—";
    const rows: Array<[string, boolean, string]> = [
      [
        v4t(locale, "pageCapabilities.architecture"),
        Boolean(report.architecture),
        report.architecture,
      ],
      [
        v4t(locale, "pageCapabilities.kernel"),
        Boolean(report.kernel),
        report.kernel ?? "—",
      ],
      [
        v4t(locale, "pageCapabilities.ipv6"),
        report.ipv6,
        report.ipv6 ? "yes" : "no",
      ],
      [
        v4t(locale, "pageCapabilities.firewallEngine"),
        Boolean(report.nftables?.present),
        report.nftables?.version ?? report.nftables?.reason ?? "—",
      ],
      [
        v4t(locale, "pageCapabilities.wireless"),
        Boolean(report.wireless?.supported),
        report.wireless?.supported
          ? [
              report.wireless?.bands,
              report.wireless?.regDomain
                ? `reg ${report.wireless.regDomain}`
                : "",
              report.wireless?.driver,
            ]
              .filter(Boolean)
              .join(" · ")
          : (report.wireless?.reason ?? "—"),
      ],
      [
        v4t(locale, "pageCapabilities.cellular"),
        Boolean(report.cellular?.supported),
        report.cellular?.reason ?? "—",
      ],
      [
        v4t(locale, "pageCapabilities.storage"),
        Boolean(storage && !storage.unavailable),
        storageDetail,
      ],
      [
        v4t(locale, "pageCapabilities.binaries"),
        Object.values(report.binaries ?? {}).some((b) => b.present),
        binaries,
      ],
    ];
    return (
      <div className="v4-table-wrap">
        <table className="v4-table">
          <thead>
            <tr>
              <th>{v4t(locale, "pageCapabilities.colFeature")}</th>
              <th>{v4t(locale, "pageCapabilities.colState")}</th>
              <th>{v4t(locale, "pageCapabilities.colDetail")}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map(([feature, available, detail]) =>
              row(feature, available, detail),
            )}
          </tbody>
        </table>
      </div>
    );
  };

  return (
    <V4PageFrame
      page={page}
      locale={locale}
      title={v4t(locale, "pageCapabilities.title")}
      subtitle={v4t(locale, "pageCapabilities.subtitle")}
    >
      <div className="v4-page-section">
        <div className="v4-card">{body()}</div>
      </div>
    </V4PageFrame>
  );
}
