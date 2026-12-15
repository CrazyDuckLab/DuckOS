import { useCallback, useEffect, useState, type ReactNode } from "react";
import { APIClient } from "../api/client";
import {
  routerProxyAPI,
  type NetworkCurrent,
  type NetworkDiff,
  type NetworkDocument,
  type NetworkTransactionStatus,
  type RouterClient,
  type RouterIntent,
  type RouterKeyRef,
  type RouterOutbound,
  type RouterRule,
} from "../api/routerProxy";
import { V4PageFrame } from "../components/PageFrame";
import { useLocale } from "../i18n/useLocale";
import { v4t } from "../i18n/v4-strings";
import type { PageMeta } from "./registry";
import "./RouterProxy.css";

const emptyIntent = (): RouterIntent => ({
  version: 1,
  ipv6Mode: "explicit-only",
  outbounds: [],
  clients: [],
});
const split = (s: string) => s.split(/[\s,]+/).filter(Boolean);
const keyRef = (s: string): RouterKeyRef | undefined => {
  if (!s.trim()) return undefined;
  const [vaultId, revision, keyId, extra] = s.trim().split("/");
  return vaultId && revision && keyId && !extra
    ? { vaultId, revision, keyId }
    : undefined;
};
const requestId = () =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (x) =>
    x.toString(16).padStart(2, "0"),
  ).join("");

export function RouterProxyPage({
  page,
  client,
}: {
  page: PageMeta;
  client: APIClient;
}) {
  const locale = useLocale();
  const tr = (key: Parameters<typeof v4t>[1]) => v4t(locale, key);
  const [current, setCurrent] = useState<NetworkCurrent | null>(null);
  const [draft, setDraft] = useState<RouterIntent | undefined>();
  const [status, setStatus] = useState<NetworkTransactionStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [watch, setWatch] = useState(false);
  const [saved, setSaved] = useState(false);
  const [protectDNS, setProtectDNS] = useState(false);
  const [review, setReview] = useState<{
    diff: NetworkDiff;
    candidate: NetworkDocument;
  } | null>(null);
  const [outbound, setOutbound] = useState({
    id: "",
    protocol: "socks" as RouterOutbound["protocol"],
    address: "",
    port: "1080",
    serverName: "",
    credential: "",
    caBundle: "",
  });
  const [device, setDevice] = useState({
    id: "",
    interfaceId: "",
    sources: "",
    defaultOutbound: "",
    dnsResolver: "",
    dnsOutbound: "",
    domains: "",
    cidrs: "",
    ruleOutbound: "block",
  });

  const refresh = useCallback(
    async (resetDraft = false, signal?: AbortSignal) => {
      const [result, state] = await Promise.all([
        routerProxyAPI.current(client, { signal }),
        routerProxyAPI.status(client, { signal }),
      ]);
      if (signal?.aborted) return;
      if (!result.ok) {
        setError(result.message);
        setCurrent(null);
        setStatus(null);
        return;
      }
      setCurrent(result.data);
      if (resetDraft) {
        setDraft(result.data.configuration.xrayRouting);
        setProtectDNS(
          result.data.configuration.dns?.leakProtection?.mode === "redirect",
        );
      }
      if (state.ok) {
        setStatus(state.data);
        setWatch(Boolean(state.data.pending));
      } else {
        setStatus(null);
        setError(state.message);
      }
    },
    [client],
  );
  useEffect(() => {
    let active = true;
    (async () => {
      const result = await routerProxyAPI.current(client);
      const state = await routerProxyAPI.status(client);
      if (!active) return;
      if (result.ok) {
        setCurrent(result.data);
        setDraft(result.data.configuration.xrayRouting);
        setProtectDNS(
          result.data.configuration.dns?.leakProtection?.mode === "redirect",
        );
      } else setError(result.message);
      if (state.ok) {
        setStatus(state.data);
        if (state.data.pending) setWatch(true);
      } else {
        setStatus(null);
        setError(state.message);
      }
    })();
    return () => {
      active = false;
    };
  }, [client]);
  useEffect(() => {
    if (!watch) return;
    const abort = new AbortController();
    let timer = 0;
    const tick = async () => {
      await refresh(false, abort.signal);
      if (!abort.signal.aborted)
        timer = window.setTimeout(() => void tick(), 1000);
    };
    timer = window.setTimeout(() => void tick(), 1000);
    return () => {
      abort.abort();
      window.clearTimeout(timer);
    };
  }, [watch, refresh]);

  const pending = status?.pending;
  const enabled = Boolean(
    current?.router?.available &&
    current.startup === "ready" &&
    current.reconciled &&
    status?.current.id === current.revision &&
    !pending &&
    !busy,
  );
  const change = (next: RouterIntent | undefined) => {
    setDraft(next);
    setReview(null);
    setSaved(false);
  };
  const addOutbound = () => {
    const credential = keyRef(outbound.credential),
      caBundle = keyRef(outbound.caBundle);
    if (
      !outbound.id ||
      !outbound.address ||
      (outbound.protocol === "vless-tls" &&
        (!credential || !outbound.serverName)) ||
      (outbound.caBundle && !caBundle)
    ) {
      setError(tr("routerProxy.invalidFields"));
      return;
    }
    const row: RouterOutbound = {
      id: outbound.id,
      protocol: outbound.protocol,
      address: outbound.address,
      port: Number(outbound.port),
    };
    if (outbound.protocol === "vless-tls") {
      row.credential = credential;
      row.serverName = outbound.serverName;
      if (caBundle) row.caBundle = caBundle;
    }
    const next = draft ?? emptyIntent();
    change({
      ...next,
      outbounds: [...next.outbounds.filter((o) => o.id !== row.id), row],
    });
    setError("");
  };
  const addClient = () => {
    if (
      !device.id ||
      !device.interfaceId ||
      !device.sources ||
      !device.defaultOutbound ||
      !device.dnsOutbound ||
      !device.dnsResolver ||
      (device.domains && device.cidrs)
    ) {
      setError(tr("routerProxy.invalidFields"));
      return;
    }
    const rules: RouterRule[] = [];
    if (device.domains)
      rules.push({
        domains: split(device.domains).map((d) =>
          d.startsWith("full:") || d.startsWith("domain:") ? d : `domain:${d}`,
        ),
        outbound: device.ruleOutbound,
      });
    if (device.cidrs)
      rules.push({ cidrs: split(device.cidrs), outbound: device.ruleOutbound });
    const row: RouterClient = {
      id: device.id,
      interfaceId: device.interfaceId,
      sources: split(device.sources).map((s) =>
        s.includes("/") ? s : `${s}/${s.includes(":") ? 128 : 32}`,
      ),
      defaultOutbound: device.defaultOutbound,
      dnsResolver: device.dnsResolver,
      dnsOutbound: device.dnsOutbound,
      onFailure: "fail-closed",
      rules,
    };
    const next = draft ?? emptyIntent();
    change({
      ...next,
      clients: [...next.clients.filter((c) => c.id !== row.id), row],
    });
    setError("");
  };
  const reviewChanges = async () => {
    if (!current) return;
    setBusy(true);
    setSaved(false);
    setError("");
    const candidate = structuredClone(current.configuration);
    if (draft) {
      if (!protectDNS) {
        setError(tr("routerProxy.dnsRequired"));
        setBusy(false);
        return;
      }
      candidate.xrayRouting = structuredClone(draft);
      candidate.dns = {
        ...candidate.dns,
        leakProtection: { mode: "redirect" },
      };
    } else delete candidate.xrayRouting;
    const result = await routerProxyAPI.diff(
      client,
      current.revision,
      candidate,
    );
    if (result.ok) setReview({ diff: result.data, candidate });
    else setError(result.message);
    setBusy(false);
  };
  const apply = async () => {
    if (!review || !current || review.diff.baseRevision !== current.revision)
      return;
    setBusy(true);
    setError("");
    setWatch(true);
    const result = await routerProxyAPI.apply(
      client,
      requestId(),
      review.diff.baseRevision,
      review.candidate,
    );
    if (!result.ok) setError(result.message);
    setReview(null);
    await refresh(false);
    setBusy(false);
  };
  const finish = async (operation: "confirm" | "rollback") => {
    if (!pending) return;
    setBusy(true);
    setError("");
    const result = await routerProxyAPI[operation](client, pending.id);
    if (!result.ok) setError(result.message);
    else if (
      result.data.receipt?.outcome ===
      (operation === "confirm" ? "committed" : "rolled-back")
    ) {
      setSaved(operation === "confirm");
      setWatch(false);
    } else setError(tr("routerProxy.receiptMissing"));
    await refresh(true);
    setBusy(false);
  };
  const field = (label: string, child: ReactNode) => (
    <label className="router-proxy-field">
      <span>{label}</span>
      {child}
    </label>
  );
  const targets = [
    "direct",
    "block",
    ...(draft?.outbounds.map((o) => o.id) ?? []),
  ];
  const targetSelect = (value: string, update: (value: string) => void) => (
    <select value={value} onChange={(e) => update(e.target.value)}>
      <option value="">—</option>
      {targets.map((id) => (
        <option key={id} value={id}>
          {id === "direct"
            ? tr("routerProxy.direct")
            : id === "block"
              ? tr("routerProxy.block")
              : id}
        </option>
      ))}
    </select>
  );

  return (
    <V4PageFrame
      page={page}
      locale={locale}
      title={tr("routerProxy.title")}
      subtitle={tr("routerProxy.description")}
    >
      <div className="router-proxy">
        <p className="v4-subtle">{tr("routerProxy.scopeNotice")}</p>
        {error && <p role="alert">{error}</p>}
        {!current ? (
          <p role="status">
            {error ? tr("routerProxy.unavailable") : tr("sys.loading")}
          </p>
        ) : (
          <>
            <div className="router-proxy-card">
              <h2>{tr("routerProxy.readback")}</h2>
              <p>
                {tr("routerProxy.revision")}: <code>{current.revision}</code>
              </p>
              <p>
                {tr("routerProxy.savedClients")}:{" "}
                {current.configuration.xrayRouting?.clients.length ?? 0}
              </p>
              <p>
                {current.router?.runtimeActive
                  ? tr("routerProxy.runtimeActive")
                  : tr("routerProxy.runtimeInactive")}
              </p>
              {!current.router?.available && (
                <p>{tr("routerProxy.unavailable")}</p>
              )}
              <button
                type="button"
                className="v4-btn-ghost"
                onClick={() => void refresh(true)}
                disabled={busy}
              >
                {tr("routerProxy.refresh")}
              </button>
            </div>
            <p>
              {tr("routerProxy.udpUnavailable")}{" "}
              {tr("routerProxy.fallbackUnavailable")}
            </p>
            {pending && (
              <div className="router-proxy-card" role="status">
                <h2>{tr("routerProxy.pending")}</h2>
                <p>
                  <code>{pending.id}</code>
                </p>
                <p>
                  {tr("routerProxy.deadline")}:{" "}
                  {Math.max(0, Math.floor(pending.remainingMs / 1000))} s
                </p>
                <button
                  type="button"
                  className="v4-btn-primary"
                  disabled={
                    busy || !pending.supportedActions.includes("confirm")
                  }
                  onClick={() => void finish("confirm")}
                >
                  {tr("routerProxy.confirm")}
                </button>
                <button
                  type="button"
                  className="v4-btn-ghost"
                  disabled={
                    busy || !pending.supportedActions.includes("rollback")
                  }
                  onClick={() => void finish("rollback")}
                >
                  {tr("routerProxy.rollback")}
                </button>
              </div>
            )}
            {saved && <p role="status">{tr("routerProxy.saved")}</p>}
            <fieldset disabled={!enabled} className="router-proxy-card">
              <legend>{tr("routerProxy.outbounds")}</legend>
              <div className="router-proxy-form">
                {field(
                  tr("routerProxy.id"),
                  <input
                    value={outbound.id}
                    onChange={(e) =>
                      setOutbound({ ...outbound, id: e.target.value })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.protocol"),
                  <select
                    value={outbound.protocol}
                    onChange={(e) =>
                      setOutbound({
                        ...outbound,
                        protocol: e.target.value as RouterOutbound["protocol"],
                      })
                    }
                  >
                    <option value="socks">SOCKS</option>
                    <option value="vless-tls">VLESS / TLS</option>
                  </select>,
                )}
                {field(
                  tr("routerProxy.address"),
                  <input
                    value={outbound.address}
                    onChange={(e) =>
                      setOutbound({ ...outbound, address: e.target.value })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.port"),
                  <input
                    type="number"
                    min="1"
                    max="65535"
                    value={outbound.port}
                    onChange={(e) =>
                      setOutbound({ ...outbound, port: e.target.value })
                    }
                  />,
                )}
                {outbound.protocol === "vless-tls" && (
                  <>
                    {field(
                      tr("routerProxy.serverName"),
                      <input
                        value={outbound.serverName}
                        onChange={(e) =>
                          setOutbound({
                            ...outbound,
                            serverName: e.target.value,
                          })
                        }
                      />,
                    )}
                    {field(
                      tr("routerProxy.credential"),
                      <input
                        autoComplete="off"
                        value={outbound.credential}
                        onChange={(e) =>
                          setOutbound({
                            ...outbound,
                            credential: e.target.value,
                          })
                        }
                      />,
                    )}
                    {field(
                      tr("routerProxy.caBundle"),
                      <input
                        autoComplete="off"
                        value={outbound.caBundle}
                        onChange={(e) =>
                          setOutbound({ ...outbound, caBundle: e.target.value })
                        }
                      />,
                    )}
                  </>
                )}
              </div>
              <p className="v4-subtle">{tr("routerProxy.credentialHint")}</p>
              <button
                type="button"
                className="v4-btn-ghost"
                onClick={addOutbound}
              >
                {tr("routerProxy.addOutbound")}
              </button>
              <ul>
                {draft?.outbounds.map((o) => (
                  <li key={o.id}>
                    <span>
                      {o.id} · {o.protocol} · {o.address}:{o.port}
                    </span>{" "}
                    <button
                      type="button"
                      className="v4-btn-ghost"
                      onClick={() =>
                        change({
                          ...draft,
                          outbounds: draft.outbounds.filter(
                            (r) => r.id !== o.id,
                          ),
                        })
                      }
                    >
                      {tr("routerProxy.remove")}
                    </button>
                  </li>
                ))}
              </ul>
            </fieldset>
            <fieldset disabled={!enabled} className="router-proxy-card">
              <legend>{tr("routerProxy.clients")}</legend>
              <div className="router-proxy-form">
                {field(
                  tr("routerProxy.id"),
                  <input
                    value={device.id}
                    onChange={(e) =>
                      setDevice({ ...device, id: e.target.value })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.interface"),
                  <select
                    value={device.interfaceId}
                    onChange={(e) =>
                      setDevice({ ...device, interfaceId: e.target.value })
                    }
                  >
                    <option value="">—</option>
                    {(current.configuration.interfaces ?? [])
                      .filter((i) => i.role === "lan")
                      .map((i) => (
                        <option value={i.id} key={i.id}>
                          {i.name}
                        </option>
                      ))}
                  </select>,
                )}
                {field(
                  tr("routerProxy.sources"),
                  <input
                    value={device.sources}
                    onChange={(e) =>
                      setDevice({ ...device, sources: e.target.value })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.defaultOutbound"),
                  targetSelect(device.defaultOutbound, (value) =>
                    setDevice({ ...device, defaultOutbound: value }),
                  ),
                )}
                {field(
                  tr("routerProxy.dnsResolver"),
                  <input
                    value={device.dnsResolver}
                    onChange={(e) =>
                      setDevice({ ...device, dnsResolver: e.target.value })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.dnsOutbound"),
                  targetSelect(device.dnsOutbound, (value) =>
                    setDevice({ ...device, dnsOutbound: value }),
                  ),
                )}
                {field(
                  tr("routerProxy.domains"),
                  <input
                    value={device.domains}
                    onChange={(e) =>
                      setDevice({
                        ...device,
                        domains: e.target.value,
                        cidrs: "",
                      })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.destinations"),
                  <input
                    value={device.cidrs}
                    onChange={(e) =>
                      setDevice({
                        ...device,
                        cidrs: e.target.value,
                        domains: "",
                      })
                    }
                  />,
                )}
                {field(
                  tr("routerProxy.ruleOutbound"),
                  targetSelect(device.ruleOutbound, (value) =>
                    setDevice({ ...device, ruleOutbound: value }),
                  ),
                )}
              </div>
              <p>{tr("routerProxy.modeFailClosed")}</p>
              <button
                type="button"
                className="v4-btn-ghost"
                onClick={addClient}
              >
                {tr("routerProxy.addClient")}
              </button>
              <ul>
                {draft?.clients.map((c) => (
                  <li key={c.id}>
                    <span>
                      {c.id} · {c.sources.join(", ")} → {c.defaultOutbound}
                    </span>{" "}
                    <button
                      type="button"
                      className="v4-btn-ghost"
                      onClick={() =>
                        change({
                          ...draft,
                          clients: draft.clients.filter((r) => r.id !== c.id),
                        })
                      }
                    >
                      {tr("routerProxy.remove")}
                    </button>
                  </li>
                ))}
              </ul>
              <button
                type="button"
                className="v4-btn-danger-ghost"
                onClick={() => change(undefined)}
              >
                {tr("routerProxy.disableRouting")}
              </button>
            </fieldset>
            <label className="router-proxy-consent">
              <input
                type="checkbox"
                disabled={!enabled}
                checked={protectDNS}
                onChange={(e) => {
                  setProtectDNS(e.target.checked);
                  setReview(null);
                  setSaved(false);
                }}
              />
              <span>{tr("routerProxy.protectDNS")}</span>
            </label>
            <button
              type="button"
              className="v4-btn-primary"
              disabled={!enabled}
              onClick={() => void reviewChanges()}
            >
              {tr("routerProxy.review")}
            </button>
            {review && (
              <div className="router-proxy-card">
                <p>{tr("routerProxy.reviewNotice")}</p>
                <ul>
                  {review.diff.findings.map((f, i) => (
                    <li key={i}>{f.code}</li>
                  ))}
                </ul>
                <button
                  type="button"
                  className="v4-btn-primary"
                  disabled={!enabled}
                  onClick={() => void apply()}
                >
                  {tr("routerProxy.apply")}
                </button>
              </div>
            )}
          </>
        )}
      </div>
    </V4PageFrame>
  );
}
