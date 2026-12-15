/**
 * P071 Hardware and Capabilities + P019 Multi-WAN topology editor —
 * API interaction tests: loading/error states, honest unsupported
 * rendering, and the no-success-before-backend-confirmation rule
 * for the topology PUT.
 */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { APIClient, type FetchResult } from "../api/client";
import { CapabilitiesPage } from "../pages/Capabilities";
import { MultiwanPage } from "../pages/Wan";
import { PAGES_BY_ID } from "../pages/registry";
import { messages } from "../i18n/messages";

function ok<T>(data: T): FetchResult<T> {
  return { ok: true, data } as FetchResult<T>;
}
function fail(message: string, status?: number): FetchResult<never> {
  return {
    ok: false,
    reason: "failed",
    message,
    status,
  } as unknown as FetchResult<never>;
}

function makeClient(): APIClient {
  const base = {
    fetchCapabilities: async () => ok(capabilityReport),
    fetchMultiwan: async () => ok(multiwanPayload),
    updateMultiWanTopology: async () => fail("topology rejected", 422),
  };
  return base as unknown as APIClient;
}

const capabilityReport = {
  schemaVersion: "1",
  architecture: "arm64",
  kernel: "6.12.0",
  ipv6: true,
  nftables: { present: true, path: "/usr/sbin/nft", version: "nftables 1.1.3" },
  binaries: {
    dnsmasq: { present: true, path: "/usr/sbin/dnsmasq" },
    mmcli: { present: false },
  },
  wireless: {
    supported: false,
    reason: "no wireless network interface present",
  },
  cellular: {
    supported: false,
    reason:
      "ModemManager (mmcli) is not installed; cellular WAN is unavailable",
  },
  storage: {
    path: "/var/lib/duckos-agent",
    freeBytes: 5 * 1024 * 1024 * 1024,
    totalBytes: 20 * 1024 * 1024 * 1024,
    readOnlyFs: false,
  },
  probedAt: 1,
};

const multiwanPayload = {
  configurationAvailable: true,
  topology: {
    schemaVersion: "1",
    groups: [
      {
        id: "wan-group",
        name: "primary",
        strategy: "active-backup",
        interval: 10_000_000_000,
        table: 10100,
        primary: "wan-1",
        members: [
          {
            id: "wan-1",
            interfaceId: "wan-a",
            gateway: "192.0.2.1",
            weight: 10,
          },
          { id: "wan-2", interfaceId: "wan-b", weight: 5 },
        ],
        probes: [
          {
            target: "192.0.2.10",
            member: "wan-1",
            method: "icmp",
            timeout: 1_000_000_000,
          },
        ],
      },
    ],
  },
  selections: {
    "wan-group": {
      groupId: "wan-group",
      memberId: "wan-2",
      interface: "wan-b",
      reason: "active-backup: primary is down, secondary is up",
      health: "ok",
    },
  },
  health: { "wan-1": "down", "wan-2": "up" },
};

const page71 = PAGES_BY_ID.get("P071")!;
const page19 = PAGES_BY_ID.get("P019")!;

describe("CapabilitiesPage (P071)", () => {
  it("renders observed facts without inventing states", async () => {
    render(
      <CapabilitiesPage
        page={page71}
        bundle={messages.en}
        client={makeClient()}
      />,
    );
    await waitFor(() => screen.getByText("Hardware and Capabilities"));
    expect(screen.getByText("arm64")).toBeTruthy();
    expect(screen.getByText(/nftables 1.1.3/)).toBeTruthy();
    // Honest unsupported states show their reason, not a fake feature.
    expect(
      screen.getByText(/no wireless network interface present/),
    ).toBeTruthy();
    expect(screen.getAllByText("Unavailable").length).toBeGreaterThanOrEqual(2);
  });

  it("renders the error state when the agent is unavailable", async () => {
    const client = makeClient();
    client.fetchCapabilities = async () => fail("Agent is unavailable", 503);
    render(
      <CapabilitiesPage page={page71} bundle={messages.en} client={client} />,
    );
    await waitFor(() => screen.getByText(/Something went wrong/i));
  });
});

describe("MultiwanPage (P019) topology editor", () => {
  it("renders groups, selections and health from the real payload shape", async () => {
    render(
      <MultiwanPage page={page19} bundle={messages.en} client={makeClient()} />,
    );
    await waitFor(() => screen.getByText("Failover topology"));
    expect(screen.getByText("wan-1")).toBeTruthy();
    expect(screen.getByText("wan-2")).toBeTruthy();
    // The selection reason is surfaced verbatim.
    expect(screen.getByText(/primary is down, secondary is up/)).toBeTruthy();
  });

  it("never reports success before the backend confirms the PUT", async () => {
    render(
      <MultiwanPage page={page19} bundle={messages.en} client={makeClient()} />,
    );
    await waitFor(() => screen.getByText("Edit topology"));
    fireEvent.click(screen.getByText("Edit topology"));
    await waitFor(() => screen.getByText("Save topology"));
    fireEvent.click(screen.getByText("Save topology"));
    await waitFor(() => screen.getByText(/Saving failed/i));
    expect(screen.queryByText("Topology saved and persisted.")).toBeNull();
  });

  it("reports success only after a confirmed PUT", async () => {
    const client = makeClient();
    client.updateMultiWanTopology = async () => ok({ status: "ok" });
    render(<MultiwanPage page={page19} bundle={messages.en} client={client} />);
    await waitFor(() => screen.getByText("Edit topology"));
    fireEvent.click(screen.getByText("Edit topology"));
    await waitFor(() => screen.getByText("Save topology"));
    fireEvent.click(screen.getByText("Save topology"));
    await waitFor(() => screen.getByText("Topology saved and persisted."));
  });

  it("renders recorded probe quality per member and honest dashes without it", async () => {
    const withQuality = {
      ...multiwanPayload,
      probeQuality: {
        "wan-1": { probes: 20, failures: 4, lossPercent: 20, rttUs: 12_340 },
        "wan-2": { probes: 18, failures: 0, lossPercent: 0, rttUs: 850 },
      },
    };
    const client = makeClient();
    client.fetchMultiwan = async () => ok(withQuality);
    render(<MultiwanPage page={page19} bundle={messages.en} client={client} />);
    await waitFor(() => screen.getByTestId("probe-loss-wan-1"));
    // Loss percentages come from the recorded-probe ring, verbatim.
    expect(screen.getByTestId("probe-loss-wan-1").textContent).toBe("20%");
    expect(screen.getByTestId("probe-rtt-wan-1").textContent).toBe("12.3 ms");
    expect(screen.getByTestId("probe-rtt-wan-2").textContent).toBe("850 µs");
    // Without a recorded ring the columns show dashes, never zeros.
    const bare = makeClient();
    render(<MultiwanPage page={page19} bundle={messages.en} client={bare} />);
    await waitFor(() => {
      expect(screen.getAllByTestId("probe-loss-wan-1").length).toBe(2);
    });
    expect(screen.getAllByTestId("probe-loss-wan-1")[1].textContent).toBe("—");
    expect(screen.getAllByTestId("probe-rtt-wan-1")[1].textContent).toBe("—");
  });
});
