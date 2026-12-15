/**
 * DuckOS V1 — Captive Portal & Hotel Mode (P066).
 *
 * Real management over the portal and hotel APIs: portal status and
 * configuration availability, guest
 * session authorize/revoke, and Hotel Mode room presets. Nothing is
 * enabled implicitly: the portal only intercepts traffic when its
 * configuration says enabled.
 */
import { useEffect, useState } from "react";
import { APIClient, type FetchResult } from "../api/client";
import { V4PageFrame } from "../components/PageFrame";
import { v4t } from "../i18n/v4-strings";
import type { Locale } from "../i18n/messages";
import { useLocale } from "../i18n/useLocale";
import type { PageMeta } from "../pages/registry";

type PortalConfig = {
  schemaVersion: string;
  enabled: boolean;
  interfaceId: string;
  interfaceName: string;
  portalPort: number;
  sessionTtl: string;
  maxSessions: number;
  walledGarden?: string[];
};

type PortalStatus = {
  configurationAvailable?: boolean;
  recoveryRequired?: boolean;
  config: PortalConfig;
  sessions: Array<{ ip: string; mac?: string; expiresAt: string }>;
  authorizedIps: string[];
  lastError?: string;
  pageListening: boolean;
};

type Room = {
  id: string;
  label?: string;
  interfaceId: string;
  portal: boolean;
  sessionTtl?: string;
  bandwidthClass?: string;
  expiresAt?: string;
};

export function PortalPage({
  page,
  client,
}: {
  page: PageMeta;
  bundle?: unknown;
  client: APIClient;
}) {
  const locale = useLocale();
  const [status, setStatus] = useState<FetchResult<unknown> | null>(null);
  const [rooms, setRooms] = useState<FetchResult<unknown> | null>(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [newIp, setNewIp] = useState("");

  const reload = (signal?: AbortSignal) => {
    client.fetchPortal({ signal }).then(setStatus);
    client.fetchHotelRooms({ signal }).then(setRooms);
  };
  useEffect(() => {
    const ctl = new AbortController();
    reload(ctl.signal);
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client]);

  const body = () => {
    if (!status || !rooms)
      return <p className="v4-mute">{v4t(locale, "sys.loading")}</p>;
    if (!status.ok)
      return (
        <p className="v4-mute" role="alert">
          {status.reason === "missing"
            ? v4t(locale, "sys.contractMissing")
            : v4t(locale, "sys.error")}{" "}
          {status.message}
        </p>
      );
    const st = status.data as PortalStatus;
    const roomDoc = rooms.ok
      ? (rooms.data as { model?: { rooms?: Room[] }; expired?: string[] })
      : null;
    const roomList = roomDoc?.model?.rooms ?? [];
    return (
      <>
        <div className="v4-card">
          <div className="v4-card-head">
            <h3>{v4t(locale, "portal.status")}</h3>
            <span
              className="v4-status-pill"
              data-tone={st.config.enabled ? "ok" : undefined}
            >
              {st.config.enabled
                ? v4t(locale, "portal.enabled")
                : v4t(locale, "portal.disabled")}
            </span>
          </div>
          <dl className="v4-keyvalue">
            <dt>{v4t(locale, "portal.interface")}</dt>
            <dd className="v4-mono">{st.config.interfaceName || "—"}</dd>
            <dt>{v4t(locale, "portal.port")}</dt>
            <dd className="v4-mono">{st.config.portalPort}</dd>
            <dt>{v4t(locale, "portal.ttl")}</dt>
            <dd className="v4-mono">{st.config.sessionTtl}</dd>
            <dt>{v4t(locale, "portal.page")}</dt>
            <dd>
              {st.pageListening
                ? v4t(locale, "portal.listening")
                : v4t(locale, "portal.notListening")}
            </dd>
            {st.lastError && (
              <>
                <dt>{v4t(locale, "portal.lastError")}</dt>
                <dd className="v4-mono">{st.lastError}</dd>
              </>
            )}
          </dl>
        </div>

        <div className="v4-card">
          <div className="v4-card-head">
            <h3>{v4t(locale, "portal.sessions")}</h3>
            <span className="meta">
              {st.sessions.length}/{st.config.maxSessions}
            </span>
          </div>
          {st.sessions.length === 0 ? (
            <p className="v4-mute">{v4t(locale, "portal.noSessions")}</p>
          ) : (
            <div className="v4-table-wrap">
              <table className="v4-table">
                <thead>
                  <tr>
                    <th>{v4t(locale, "portal.colIp")}</th>
                    <th>{v4t(locale, "portal.colMac")}</th>
                    <th>{v4t(locale, "portal.colExpires")}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {st.sessions.map((s) => (
                    <tr key={s.ip}>
                      <td className="v4-mono">{s.ip}</td>
                      <td className="v4-mono">{s.mac || "—"}</td>
                      <td>{new Date(s.expiresAt).toLocaleString()}</td>
                      <td>
                        <button
                          className="v4-btn"
                          type="button"
                          disabled={busy}
                          onClick={async () => {
                            setBusy(true);
                            setError(null);
                            const r = await client.revokePortalSession(s.ip);
                            setBusy(false);
                            if (!r.ok)
                              setError(r.message || `HTTP ${r.status}`);
                            reload();
                          }}
                        >
                          {v4t(locale, "portal.revoke")}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <form
            className="v4-form-row"
            onSubmit={async (e) => {
              e.preventDefault();
              if (!newIp) return;
              setBusy(true);
              setError(null);
              const r = await client.authorizePortalSession(newIp);
              setBusy(false);
              if (r.ok) {
                setNotice(v4t(locale, "portal.grantedOk"));
                setNewIp("");
              } else {
                setError(r.message || `HTTP ${r.status ?? "error"}`);
              }
              reload();
            }}
          >
            <input
              value={newIp}
              onChange={(e) => setNewIp(e.target.value)}
              placeholder="198.51.100.42"
              aria-label={v4t(locale, "portal.authorizeIp")}
              className="v4-mono"
              required
            />
            <button
              className="v4-btn"
              type="submit"
              disabled={
                busy || !st.config.enabled || Boolean(st.recoveryRequired)
              }
            >
              {v4t(locale, "portal.authorize")}
            </button>
          </form>
        </div>

        <div className="v4-card">
          <div className="v4-card-head">
            <h3>{v4t(locale, "portal.rooms")}</h3>
            <span className="meta">{v4t(locale, "portal.roomsHint")}</span>
          </div>
          {!rooms.ok ? (
            <p className="v4-mute">{v4t(locale, "sys.contractMissing")}</p>
          ) : roomList.length === 0 ? (
            <p className="v4-mute">{v4t(locale, "portal.noRooms")}</p>
          ) : (
            <div className="v4-table-wrap">
              <table className="v4-table">
                <thead>
                  <tr>
                    <th>{v4t(locale, "portal.colRoom")}</th>
                    <th>{v4t(locale, "portal.colRoomIface")}</th>
                    <th>{v4t(locale, "portal.colPortal")}</th>
                    <th>{v4t(locale, "portal.colCheckout")}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {roomList.map((r) => (
                    <tr key={r.id}>
                      <td className="v4-mono">
                        {r.id}
                        {r.label ? ` · ${r.label}` : ""}
                      </td>
                      <td className="v4-mono">{r.interfaceId}</td>
                      <td>{r.portal ? v4t(locale, "portal.bound") : "—"}</td>
                      <td>
                        {r.expiresAt
                          ? new Date(r.expiresAt).toLocaleString()
                          : "—"}
                      </td>
                      <td>
                        <button
                          className="v4-btn"
                          type="button"
                          disabled={busy}
                          onClick={async () => {
                            setBusy(true);
                            setError(null);
                            const res = await client.removeHotelRoom(r.id);
                            setBusy(false);
                            if (!res.ok)
                              setError(res.message || `HTTP ${res.status}`);
                            reload();
                          }}
                        >
                          {v4t(locale, "portal.checkout")}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {!st.configurationAvailable && (
            <p role="status">{v4t(locale, "portal.safeApplyUnavailable")}</p>
          )}
          <RoomForm
            client={client}
            locale={locale}
            busy={
              busy || !st.configurationAvailable || Boolean(st.recoveryRequired)
            }
            onDone={(msg) => {
              setNotice(msg);
              reload();
            }}
            onError={setError}
          />
        </div>
      </>
    );
  };

  return (
    <V4PageFrame page={page} locale={locale}>
      <div className="v4-page-section">
        {notice && <p className="v4-mute">{notice}</p>}
        {error && (
          <p className="v4-mute" role="alert">
            {v4t(locale, "portal.actionFailed")} {error}
          </p>
        )}
        <div className="v4-card">{body()}</div>
      </div>
    </V4PageFrame>
  );
}

function RoomForm({
  client,
  locale,
  busy,
  onDone,
  onError,
}: {
  client: APIClient;
  locale: Locale;
  busy: boolean;
  onDone: (msg: string) => void;
  onError: (msg: string | null) => void;
}) {
  const [id, setId] = useState("");
  const [iface, setIface] = useState("guest");
  const [ttl, setTtl] = useState("4h");
  const [checkout, setCheckout] = useState("");
  return (
    <form
      className="v4-form-row"
      onSubmit={async (e) => {
        e.preventDefault();
        if (!id || !iface) return;
        const room: Room = {
          id,
          interfaceId: iface,
          portal: true,
          sessionTtl: ttl || undefined,
          expiresAt: checkout ? new Date(checkout).toISOString() : undefined,
        };
        const r = await client.upsertHotelRoom(room);
        if (r.ok) {
          onDone(v4t(locale, "portal.roomSaved"));
          setId("");
        } else {
          onError(r.message || `HTTP ${r.status ?? "error"}`);
        }
      }}
    >
      <input
        value={id}
        onChange={(e) => setId(e.target.value)}
        placeholder="room-101"
        aria-label={v4t(locale, "portal.colRoom")}
        required
        className="v4-mono"
      />
      <input
        value={iface}
        onChange={(e) => setIface(e.target.value)}
        aria-label={v4t(locale, "portal.colRoomIface")}
        className="v4-mono"
        required
      />
      <input
        value={ttl}
        onChange={(e) => setTtl(e.target.value)}
        aria-label={v4t(locale, "portal.ttl")}
        className="v4-mono"
      />
      <input
        type="datetime-local"
        value={checkout}
        onChange={(e) => setCheckout(e.target.value)}
        aria-label={v4t(locale, "portal.colCheckout")}
      />
      <button className="v4-btn" type="submit" disabled={busy}>
        {v4t(locale, "portal.addRoom")}
      </button>
    </form>
  );
}
