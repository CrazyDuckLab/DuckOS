/**
 * DuckOS V1 — Firewall observation pages (P041/P043/P044) contract.
 *
 * Pins the projection of the LIVE nftables readback: per-rule
 * chain/hook/statement summaries from the observed objects, NAT
 * filtering that keeps only dnat/snat/masquerade/redirect rules,
 * honest empty states — and no invented entries.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import type { Collection } from "../api/types";
import { FirewallObjectsPage } from "../configurators/firewall_observed";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

function page(id: string, name: string): PageMeta {
  return {
    id,
    name,
    route: "/firewall/x",
    section: "firewall",
    icon: "shield",
    question: "?",
    implemented: true,
    features: "observed",
    packages: "agent",
    columns: "x",
    filters: "x",
    risk: "I",
    dependencies: "agent",
    runtime: "nft readback",
    diagnostics: "Doctor",
    easyHint: "",
  };
}
const P041 = page("P041", "Access Policies");
const P043 = page("P043", "NAT");

const RULES: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    snapshotId: "agent-linux-abc123def456",
    total: 2,
    complete: true,
    items: [
      {
        ref: {
          kind: "network.firewall.rule",
          id: "network.firewall.rule-aa11",
        },
        displayName: "network.firewall.rule-aa11",
        observed: {
          family: "inet",
          chain: "fwrules-input",
          rules: [{ match: "tcp dport 443", target: "accept" }],
        },
      },
      {
        ref: {
          kind: "network.firewall.rule",
          id: "network.firewall.rule-bb22",
        },
        displayName: "network.firewall.rule-bb22",
        observed: {
          family: "ip",
          chain: "dstnat",
          rules: [{ dnat: "to 10.0.0.40:8080" }],
        },
      },
    ],
  },
};

class ObjectsClient extends APIClient {
  constructor(private payload: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchObjects(): Promise<FetchResult<Collection>> {
    return Promise.resolve(this.payload as FetchResult<Collection>);
  }
}

describe("Firewall observed pages", () => {
  it("projects chain and statement summaries from the live ruleset", async () => {
    const view = render(
      <FirewallObjectsPage
        page={P041}
        bundle={messages.en as Messages}
        client={new ObjectsClient(RULES)}
        kind="network.firewall.rule"
      />,
    );
    expect(await view.findByTestId("fw-row-0")).toBeTruthy();
    expect(view.getByText("fwrules-input")).toBeTruthy();
    expect(view.getByText(/tcp dport 443/)).toBeTruthy();
    expect(view.getByText(/snapshot agent-linux/)).toBeTruthy();
  });

  it("P043 keeps only NAT statements and is honest without any", async () => {
    const view = render(
      <FirewallObjectsPage
        page={P043}
        bundle={messages.en as Messages}
        client={new ObjectsClient(RULES)}
        kind="network.firewall.rule"
        natOnly
      />,
    );
    await waitFor(() => {
      expect(
        view.getAllByText(/dnat to 10.0.0.40:8080/).length,
      ).toBeGreaterThanOrEqual(1);
    });
    // The plain accept rule is filtered out of the NAT projection.
    expect(view.queryByText(/fwrules-input/)).toBeNull();
  });

  it("renders the honest empty state when the ruleset carries none", async () => {
    const view = render(
      <FirewallObjectsPage
        page={P041}
        bundle={messages.en as Messages}
        client={
          new ObjectsClient({
            ok: true,
            age: 0,
            data: { total: 0, complete: true, items: [] },
          })
        }
        kind="network.firewall.rule"
      />,
    );
    await waitFor(() => {
      expect(view.getByTestId("fw-empty").textContent).toContain(
        "carries no objects",
      );
    });
  });

  it("surfaces the agent error honestly", async () => {
    const view = render(
      <FirewallObjectsPage
        page={P041}
        bundle={messages.en as Messages}
        client={
          new ObjectsClient({
            ok: false,
            reason: "failed",
            message: "Agent Linux source is unavailable",
            status: 503,
          })
        }
        kind="network.firewall.rule"
      />,
    );
    await waitFor(() => {
      expect(view.getByText(/unavailable/)).toBeTruthy();
    });
  });
});
