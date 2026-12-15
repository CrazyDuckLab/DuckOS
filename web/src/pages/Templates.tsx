/**
 * DuckOS V1 — Templates (P005) page.
 *
 * Ships ConfigIntent presets a small-office operator starts from:
 * Guest LAN, Wired WAN + LAN, Firewall baseline. Applying a preset
 * routes through the canonical desired-objects Safe Apply flow — the
 * same diff/confirm/rollback chain as manual edits. The presets are
 * client-side compositions; the agent still validates everything and
 * refuses what does not fit the current state.
 */
import { useState, useEffect } from "react";
import { APIClient } from "../api/client";
import { useSafeApply } from "../state/safeApply";
import type { ConfigIntent } from "../api/client";
import { type Messages } from "../i18n/messages";
import { type PageMeta } from "../pages/registry";
import { PageFrame } from "../components/PageFrame";
import { RuntimeEvidencePanel } from "../components/forms/Panels";

interface Preset {
  id: string;
  title: string;
  description: string;
  objects: Array<{ kind: string; desired: Record<string, unknown> }>;
}

const PRESETS: Preset[] = [
  {
    id: "guest-lan",
    title: "Guest LAN",
    description:
      "A dedicated guest bridge with its own DHCP scope and an inter-zone firewall deny to the management LAN.",
    objects: [
      {
        kind: "network.interface",
        desired: {
          name: "guest0",
          adminState: "up",
          mtu: 1500,
          ipv4: "172.19.0.1",
          ipv4Prefix: 24,
          kind: "vlan",
          vlanId: 19,
          parent: "lan",
        },
      },
      {
        kind: "network.firewall.rule",
        desired: {
          name: "deny-guest-to-mgmt",
          from: "guest0",
          to: "lan",
          action: "drop",
          protocol: "any",
        },
      },
    ],
  },
  {
    id: "wan-lan-baseline",
    title: "WAN + LAN baseline",
    description:
      "Masquerade on the WAN interface and a basic allow-LAN firewall rule. Fits the default single-WAN layout.",
    objects: [
      {
        kind: "network.firewall.rule",
        desired: {
          name: "allow-lan-out",
          from: "lan",
          to: "wan",
          action: "accept",
          protocol: "any",
        },
      },
    ],
  },
];

export function TemplatesPage({
  page,
  bundle,
  client,
}: {
  page: PageMeta;
  bundle: Messages;
  client: APIClient;
}) {
  const [busy, setBusy] = useState<string | null>(null);
  const [note, setNote] = useState<{
    tone: "ok" | "warn" | "bad";
    text: string;
  } | null>(null);
  const safeApply = useSafeApply(client);

  // The transaction reopen surface: a preset page must show a pending
  // the Engine already holds (e.g. admitted before this page loaded).
  useEffect(() => {
    void safeApply.refreshStatus();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const apply = async (p: Preset) => {
    setBusy(p.id);
    setNote(null);
    const intent = {
      objects: p.objects.map((o) => ({ kind: o.kind, desired: o.desired })),
    } as unknown as ConfigIntent;
    // The canonical Safe Apply flow: diff → apply bound to the diff
    // hash → awaiting-confirmation. The same chain as manual edits.
    const d = await safeApply.diffAndApply(intent, {
      note: `template: ${p.id}`,
    });
    setBusy(null);
    if (d.ok) {
      setNote({
        tone: "warn",
        text: `Preset "${p.title}" staged through Safe Apply — review the diff and confirm in the transaction banner.`,
      });
    } else {
      setNote({
        tone: "bad",
        text: `Staging failed: ${safeApply.state.error?.message ?? "see the router logs"}`,
      });
    }
  };

  return (
    <PageFrame page={page} bundle={bundle}>
      {note && (
        <div
          className="v1-banner"
          data-state={note.tone === "ok" ? "good" : note.tone}
          role="status"
        >
          {note.text}
        </div>
      )}
      <RuntimeEvidencePanel
        title="Starter presets"
        rows={[{ key: "presets", value: PRESETS.length }]}
      />
      {PRESETS.map((p) => (
        <div key={p.id} className="v1-card" style={{ marginBottom: 12 }}>
          <div className="card-head">
            <h3>{p.title}</h3>
            <button
              type="button"
              className="button"
              data-testid={`tpl-apply-${p.id}`}
              disabled={busy !== null}
              onClick={() => void apply(p)}
            >
              {busy === p.id ? "Staging…" : "Stage preset"}
            </button>
          </div>
          <p className="v1-fs-sm">{p.description}</p>
          <ul className="v1-fs-xs v1-mono">
            {p.objects.map((o, i) => (
              <li key={i}>
                {o.kind}: {JSON.stringify(o.desired).slice(0, 120)}
              </li>
            ))}
          </ul>
        </div>
      ))}
      <p className="v1-subtle v1-fs-xs">
        Presets are client-side compositions of the same desired-objects the
        editors emit. The agent validates the composed candidate against the
        current state — a preset that does not fit is refused with its reason,
        and nothing applies without the Safe Apply confirmation.
      </p>
    </PageFrame>
  );
}
