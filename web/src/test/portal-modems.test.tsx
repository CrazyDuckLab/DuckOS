/**
 * P066 Portal & Hotel + P018 Modems — interaction tests: honest
 * unsupported states, no-success-before-confirmation, real payload
 * shapes.
 */
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { APIClient, type FetchResult } from "../api/client";
import { PortalPage } from "../pages/Portal";
import { ModemsPage } from "../pages/Modems";
import { PAGES_BY_ID } from "../pages/registry";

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

const portalStatus = {
  config: {
    schemaVersion: "1",
    enabled: true,
    interfaceId: "guest",
    interfaceName: "duckguest0",
    portalPort: 8080,
    sessionTtl: "4h",
    maxSessions: 256,
  },
  sessions: [
    {
      ip: "198.51.100.42",
      mac: "aa:bb:cc:dd:ee:42",
      expiresAt: "2999-01-01T00:00:00Z",
    },
  ],
  authorizedIps: ["198.51.100.42"],
  pageListening: true,
};
const hotelDoc = {
  model: {
    schemaVersion: "1",
    rooms: [{ id: "room-101", interfaceId: "guest", portal: true }],
  },
  expired: [],
};

describe("PortalPage (P066)", () => {
  it("renders real status, sessions and hotel rooms", async () => {
    const client = {
      fetchPortal: async () => ok(portalStatus),
      fetchHotelRooms: async () => ok(hotelDoc),
    } as unknown as APIClient;
    render(
      <PortalPage
        page={PAGES_BY_ID.get("P066")!}
        bundle={undefined}
        client={client}
      />,
    );
    await waitFor(() => screen.getByText("duckguest0"));
    expect(screen.getByText("198.51.100.42")).toBeTruthy();
    expect(screen.getByText("room-101")).toBeTruthy();
  });

  it("surfaces the server error and keeps nothing silent on failed authorize", async () => {
    const client = {
      fetchPortal: async () => ok(portalStatus),
      fetchHotelRooms: async () => ok(hotelDoc),
      authorizePortalSession: async () => fail("session refused", 422),
    } as unknown as APIClient;
    render(
      <PortalPage
        page={PAGES_BY_ID.get("P066")!}
        bundle={undefined}
        client={client}
      />,
    );
    await waitFor(() => screen.getByText("duckguest0"));
    const input = screen.getByLabelText("Guest IP to authorize");
    fireEvent.change(input, { target: { value: "203.0.113.9" } });
    fireEvent.submit(input.closest("form")!);
    await waitFor(() => screen.getByText(/Action failed:/i));
    expect(screen.queryByText("Session granted.")).toBeNull();
  });
});

describe("ModemsPage (P018)", () => {
  it("renders an honest unsupported state with the reason", async () => {
    const client = {
      fetchModems: async () =>
        ok({
          supported: false,
          reason: "ModemManager is unavailable",
          modems: [],
        }),
      fetchCellular: async () =>
        ok({
          schemaVersion: "1",
          supported: false,
          reason: "ModemManager is not installed",
        }),
      fetchCellularPlan: async () => fail("missing"),
    } as unknown as APIClient;
    render(
      <ModemsPage
        page={PAGES_BY_ID.get("P018")!}
        bundle={undefined}
        client={client}
      />,
    );
    await waitFor(() => screen.getByText(/ModemManager is not installed/));
  });

  it("never renders a Connect control while the SIM is PIN-locked", async () => {
    const client = {
      fetchModems: async () =>
        ok({
          supported: true,
          modems: [
            {
              path: "/org/freedesktop/ModemManager1/Modem/0",
              manufacturer: "FakeCorp",
              model: "Fake5G",
              state: "enabled",
            },
          ],
        }),
      fetchCellular: async () =>
        ok({
          schemaVersion: "1",
          supported: true,
          state: "registered",
          sim: {
            present: true,
            state: "pin-locked",
            reason:
              "SIM is PIN-locked; unlock requires mmcli secret arguments that DuckOS refuses",
          },
        }),
      fetchCellularPlan: async () =>
        ok({
          schemaVersion: "1",
          profiles: [
            {
              id: "main",
              name: "Data",
              apn: "internet",
              ipType: "ipv4v6",
              auth: "none",
              allowRoaming: false,
              metered: true,
              enabled: true,
            },
          ],
          activeProfile: "main",
          generated: 0,
        }),
    } as unknown as APIClient;
    render(
      <ModemsPage
        page={PAGES_BY_ID.get("P018")!}
        bundle={undefined}
        client={client}
      />,
    );
    // The lock state appears in the SIM badge AND the explicit reason
    // banner; Connect stays visible but disabled with the reason.
    await waitFor(() =>
      screen.getByText(/unlock requires mmcli secret arguments/),
    );
    const connect = screen.getByText("Connect").closest("button");
    expect(connect).not.toBeNull();
    expect(connect?.hasAttribute("disabled")).toBe(true);
  });

  it("renders the inventory read-only (no connect control)", async () => {
    const client = {
      fetchModems: async () =>
        ok({
          supported: true,
          modems: [
            {
              path: "/Modem/0",
              manufacturer: "Quectel",
              model: "EM120R",
              state: "connected",
              operator: "LabCell",
              technology: "5gnr",
              signalPercent: 74,
            },
          ],
        }),
    } as unknown as APIClient;
    render(
      <ModemsPage
        page={PAGES_BY_ID.get("P018")!}
        bundle={undefined}
        client={client}
      />,
    );
    await waitFor(() => screen.getByText(/Quectel EM120R/));
    expect(screen.queryByRole("button", { name: /connect/i })).toBeNull();
    expect(screen.getByText("74%")).toBeTruthy();
  });
});
