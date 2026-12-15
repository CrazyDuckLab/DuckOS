/**
 * DuckOS V1 — Firewall Analysis (P046) page contract.
 *
 * Pins the hardening checks over the live ruleset: input-drop and
 * established/related satisfied by the observed rules, world-open
 * management port detection with the first exposed rule shown, NAT
 * informational finding, and honest error states.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient } from "../api/client";
import type { Collection } from "../api/types";
import type { FetchResult } from "../api/client";
import { FirewallAnalysisPage } from "../pages/FirewallAnalysis";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P046",
  name: "Firewall Analysis",
  route: "/firewall/analysis",
  section: "firewall",
  icon: "analysis",
  question: "Does the firewall follow the baseline?",
  implemented: true,
  features: "hardening checks",
  packages: "agent",
  columns: "Finding; severity",
  filters: "severity",
  risk: "I",
  dependencies: "agent",
  runtime: "live ruleset readback",
  diagnostics: "Doctor",
  easyHint: "Check the firewall baseline.",
};

function rulesPayload(
  rules: Array<Record<string, unknown>>,
): FetchResult<unknown> {
  return {
    ok: true,
    age: 0,
    data: {
      total: rules.length,
      complete: true,
      items: rules.map((observed, i) => ({
        ref: { kind: "network.firewall.rule", id: `rule-${i}` },
        displayName: `rule-${i}`,
        observed,
      })),
    },
  };
}

const HARDENED = rulesPayload([
  {
    family: "inet",
    chain: "fwrules-input",
    rules: [
      { match: "ct state established,related", verdict: "accept" },
      { match: "tcp dport 443", verdict: "drop" },
    ],
  },
]);

const EXPOSED = rulesPayload([
  {
    family: "inet",
    chain: "fwrules-input",
    rules: [
      { match: "ct state established,related", verdict: "accept" },
      { match: "tcp dport 22", verdict: "accept" },
    ],
  },
]);

class FwClient extends APIClient {
  constructor(private payload: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchObjects(): Promise<FetchResult<Collection>> {
    return Promise.resolve(this.payload as FetchResult<Collection>);
  }
}

describe("Firewall Analysis page (P046)", () => {
  it("marks a hardened ruleset ok and reports NAT absence as warn", async () => {
    const view = render(
      <FirewallAnalysisPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={new FwClient(HARDENED)}
      />,
    );
    expect(
      await view
        .findByTestId("finding-input-drop")
        .then((el) => el.textContent),
    ).toContain("Input drop path present");
    expect(view.getByTestId("finding-established").textContent).toContain(
      "Established/related",
    );
    expect(view.getByTestId("finding-mgmt").textContent).toContain(
      "No world-open management ports",
    );
    expect(view.getByTestId("finding-nat").textContent).toContain(
      "No NAT statements",
    );
  });

  it("flags world-open management ports critical and shows the rule", async () => {
    const view = render(
      <FirewallAnalysisPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={new FwClient(EXPOSED)}
      />,
    );
    const mgmt = await view.findByTestId("finding-mgmt");
    expect(mgmt.textContent).toContain("Management port exposure");
    expect(view.getByTestId("finding-mgmt-example").textContent).toContain(
      "dport",
    );
  });

  it("is honest when the ruleset cannot be read", async () => {
    const view = render(
      <FirewallAnalysisPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={
          new FwClient({
            ok: false,
            reason: "failed",
            message: "nftables runtime is unavailable",
            status: 503,
          })
        }
      />,
    );
    await waitFor(() => {
      expect(view.getByText(/nftables runtime is unavailable/)).toBeTruthy();
    });
  });
});
