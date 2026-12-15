/**
 * DuckOS V1 — Bridges (P008) and Bonds (P009) kernel readback pages.
 *
 * Pins the observation plane: the tables render the real linkfacts
 * snapshot (bridge members, VLAN filter / STP flags, bond mode,
 * members, honest LACP aggregate) and honest empty states.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { BridgesPage, BondsPage } from "../configurators/linkfacts";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const BRIDGES: PageMeta = {
  id: "P008",
  name: "Bridges and FDB",
  route: "/interfaces/bridges",
  section: "interfaces",
  icon: "bridge",
  question: "Which bridges exist?",
  implemented: true,
  features: "kernel bridge readback",
  packages: "agent",
  columns: "Bridge; members; vlan",
  filters: "bridge",
  risk: "I",
  dependencies: "overview",
  runtime: "kernel readback",
  diagnostics: "Doctor",
  easyHint: "See bridge ports.",
};
const BONDS: PageMeta = {
  id: "P009",
  name: "Bonding / LACP",
  route: "/interfaces/bonds",
  section: "interfaces",
  icon: "bond",
  question: "Which bonds exist?",
  implemented: true,
  features: "kernel bond readback",
  packages: "agent",
  columns: "Bond; mode; members",
  filters: "bond",
  risk: "I",
  dependencies: "overview",
  runtime: "kernel readback",
  diagnostics: "Doctor",
  easyHint: "See bonded links.",
};

const FACTS: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    schemaVersion: 1,
    sysClassNet: "/sys/class/net",
    bridges: [
      {
        name: "br-lan",
        members: ["eth0", "eth1"],
        vlanFiltering: true,
        stp: false,
      },
    ],
    bonds: [
      {
        name: "bond0",
        mode: "802.3ad",
        members: ["eth2", "eth3"],
        lacpState: "up",
      },
      {
        name: "bond1",
        mode: "active-backup",
        members: ["eth4"],
        lacpState: "mixed",
      },
    ],
  },
};

class FactsClient extends APIClient {
  constructor(private payload: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchLinkFacts(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.payload);
  }
}

describe("Bridges page (P008)", () => {
  it("renders the kernel bridge readback", async () => {
    const view = render(
      <BridgesPage
        page={BRIDGES}
        bundle={messages.en as Messages}
        client={new FactsClient(FACTS)}
      />,
    );
    const row = await view.findByTestId("bridge-br-lan");
    expect(row.textContent).toContain("eth0, eth1");
    expect(view.getByText("on")).toBeTruthy();
    expect(view.getByText("off")).toBeTruthy();
  });

  it("is honest when no bridges exist", async () => {
    const view = render(
      <BridgesPage
        page={BRIDGES}
        bundle={messages.en as Messages}
        client={
          new FactsClient({
            ok: true,
            age: 0,
            data: { bridges: [], bonds: [] },
          })
        }
      />,
    );
    await waitFor(() => {
      expect(view.getByText("No kernel bridges present.")).toBeTruthy();
    });
  });
});

describe("Bonds page (P009)", () => {
  it("renders mode, members and the honest LACP aggregate", async () => {
    const view = render(
      <BondsPage
        page={BONDS}
        bundle={messages.en as Messages}
        client={new FactsClient(FACTS)}
      />,
    );
    const up = await view.findByTestId("bond-bond0");
    expect(up.textContent).toContain("802.3ad");
    expect(up.textContent).toContain("eth2, eth3");
    const mixed = view.getByTestId("bond-bond1");
    expect(mixed.textContent).toContain("active-backup");
    expect(mixed.textContent).toContain("mixed");
  });
});
