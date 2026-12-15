// shell-boundary-reset.test.tsx: two installed-witness regressions from
// the duck-lab-a traversal (build 9f2d229):
//   1. DhcpLeasesPage rendered hooks AFTER early returns — moving from
//      the loading render to the data render changed the hook count and
//      crashed the page with React #310 (overview 200 on the installed
//      backend; the API-503 smoke pins never hit the success path).
//   2. The route ErrorBoundary kept its fallback across hash
//      navigation: one caught error poisoned every subsequent route
//      until a full reload. App.tsx now keys the boundary by route.
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { APIClient } from "../api/client";
import { DhcpLeasesPage } from "../configurators/dns";
import { PAGES_BY_ID } from "../pages/registry";
import { messages } from "../i18n/messages";
import { PrefsContext, initialPrefs } from "../state/store";
import { ErrorBoundary } from "../components/ErrorBoundary";

const leasesPage = PAGES_BY_ID.get("P057")!;

// Real /overview bytes recorded from the installed backend (duck-lab-a,
// 9f2d229) — the typed client rejects synthetic shapes.
const overviewOk = {
  schemaVersion: "1",
  observedAt: "2026-11-14T22:20:15.831083701Z",
  environment: "test",
  system: {
    hostname: "duck-lab-a",
    kernel: "6.12.107+deb13-amd64",
    os: "Debian GNU/Linux 13 (trixie)",
    architecture: "amd64",
    uptimeSeconds: 4548.5,
  },
  cpu: { logicalCores: 4, usagePercent: 0, loadAverage: [0.07, 0.02, 0] },
  memory: {
    totalBytes: 990601216,
    availableBytes: 440053760,
    usedBytes: 550547456,
  },
  storage: [
    {
      mountpoint: "/",
      filesystem: "ext",
      totalBytes: 28875755520,
      availableBytes: 13709148160,
      usedBytes: 13673857024,
    },
  ],
  interfaces: [
    {
      name: "lo",
      index: 1,
      mtu: 65536,
      mac: "",
      state: "up",
      addresses: [
        { address: "127.0.0.1", family: "ipv4", prefixLength: 8 },
        { address: "::1", family: "ipv6", prefixLength: 128 },
      ],
    },
    {
      name: "eth2",
      index: 4,
      mtu: 1500,
      mac: "00:15:5d:04:07:1b",
      state: "up",
      addresses: [
        { address: "198.51.200.20", family: "ipv4", prefixLength: 24 },
        {
          address: "fe80::215:5dff:fe04:71b",
          family: "ipv6",
          prefixLength: 64,
        },
      ],
    },
  ],
  routes: [
    {
      family: "ipv4",
      destination: "default",
      gateway: "172.29.1.254",
      device: "eth0",
      protocol: "",
      scope: "",
      table: "main",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "172.29.0.0/16",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "link",
      table: "main",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.100.0/24",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "link",
      table: "main",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.200.0/24",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "link",
      table: "main",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "127.0.0.0/8",
      gateway: "",
      device: "lo",
      protocol: "kernel",
      scope: "host",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "127.0.0.1",
      gateway: "",
      device: "lo",
      protocol: "kernel",
      scope: "host",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "127.255.255.255",
      gateway: "",
      device: "lo",
      protocol: "kernel",
      scope: "link",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "172.29.4.159",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "host",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "172.29.255.255",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "link",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.100.20",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "host",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.100.255",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "link",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.200.20",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "host",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv4",
      destination: "198.51.200.255",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "link",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv6",
      destination: "fe80::/64",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "",
      table: "main",
      metric: 256,
    },
    {
      family: "ipv6",
      destination: "fe80::/64",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "",
      table: "main",
      metric: 256,
    },
    {
      family: "ipv6",
      destination: "fe80::/64",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "",
      table: "main",
      metric: 256,
    },
    {
      family: "ipv6",
      destination: "::1",
      gateway: "",
      device: "lo",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv6",
      destination: "fe80::215:5dff:fe04:707",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv6",
      destination: "fe80::215:5dff:fe04:71a",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv6",
      destination: "fe80::215:5dff:fe04:71b",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 0,
    },
    {
      family: "ipv6",
      destination: "ff00::/8",
      gateway: "",
      device: "eth0",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 256,
    },
    {
      family: "ipv6",
      destination: "ff00::/8",
      gateway: "",
      device: "eth2",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 256,
    },
    {
      family: "ipv6",
      destination: "ff00::/8",
      gateway: "",
      device: "eth1",
      protocol: "kernel",
      scope: "",
      table: "local",
      metric: 256,
    },
  ],
  dns: {
    nameservers: ["172.29.1.1"],
    searchDomains: ["stremberg.local"],
    source: "/etc/resolv.conf",
  },
  services: [
    {
      name: "duck-api.service",
      loadState: "loaded",
      activeState: "active",
      subState: "running",
    },
    {
      name: "duck-agent.service",
      loadState: "loaded",
      activeState: "active",
      subState: "running",
    },
    {
      name: "ssh.service",
      loadState: "loaded",
      activeState: "active",
      subState: "running",
    },
    {
      name: "systemd-networkd.service",
      loadState: "loaded",
      activeState: "active",
      subState: "running",
    },
    {
      name: "systemd-resolved.service",
      loadState: "not-found",
      activeState: "inactive",
      subState: "dead",
    },
    {
      name: "nftables.service",
      loadState: "loaded",
      activeState: "inactive",
      subState: "dead",
    },
  ],
  nftables: { status: "unavailable", tables: 0, chains: 0, rules: 0 },
  issues: [
    {
      component: "nftables",
      code: "nftables_unavailable",
      message:
        "nftables ruleset is unavailable, denied, or exceeds the observation limit.",
    },
  ],
} as unknown;

function leasesHarness() {
  const client = new APIClient({ token: "fixture", locale: "en" });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: RequestInfo | URL) => {
      const p = String(path);
      if (p.includes("/api/v1/overview")) return Response.json(overviewOk);
      // The lease feed is unavailable (older agent): the page must fall
      // back to the derived per-interface view and say so.
      return Response.json(
        {
          error: {
            category: "agent_unavailable",
            code: "agent_unavailable",
            message: "fixture missing",
          },
        },
        { status: 503 },
      );
    }),
  );
  return render(
    <PrefsContext.Provider
      value={{ state: { ...initialPrefs, locale: "en" }, dispatch: () => {} }}
    >
      <DhcpLeasesPage page={leasesPage} bundle={messages.en} client={client} />
    </PrefsContext.Provider>,
  );
}

describe("installed shell regressions", () => {
  it("dhcp/leases renders after the overview resolves (no hook-order crash)", async () => {
    const { container } = leasesHarness();
    // Loading first...
    expect(screen.getByText(/loading/i)).toBeTruthy();
    // ...then the success render MUST mount without crashing. Before
    // the fix this threw "Rendered fewer hooks than expected" because
    // useState/useEffect lived after the early returns.
    await waitFor(() =>
      expect(screen.getByText(/observed leases/i)).toBeTruthy(),
    );
    expect(container.textContent).toContain("eth2");
    expect(container.textContent).toContain("198.51.200.20");
  });

  it("dhcp/leases falls back to the derived view when the lease feed is unavailable", async () => {
    leasesHarness();
    await waitFor(() =>
      expect(
        screen.getByText(/derived from \/overview.interfaces/i),
      ).toBeTruthy(),
    );
    expect(screen.getByText(/observed leases \(derived\)/i)).toBeTruthy();
  });

  it("a route ErrorBoundary keyed by route resets on navigation", async () => {
    function Bomb({ armed }: { armed: boolean }) {
      if (armed) throw new Error("route render failure");
      return <h1>known-good</h1>;
    }
    function Harness({ route }: { route: string }) {
      // Mirror App.tsx: the boundary instance is keyed by the route, so
      // navigation remounts it and clears the caught error. armed is
      // derived from the prop — a route change must produce a healthy
      // subtree.
      return (
        <ErrorBoundary key={route}>
          <Bomb armed={route === "/broken"} />
        </ErrorBoundary>
      );
    }
    const { rerender } = render(<Harness route="/broken" />);
    // The fallback is up for the broken route.
    expect(screen.getByText(/unexpected error/i)).toBeTruthy();
    // Navigation to a healthy route must NOT keep the stale fallback.
    rerender(<Harness route="/healthy" />);
    await waitFor(() => expect(screen.getByText("known-good")).toBeTruthy());
    expect(screen.queryByText(/unexpected error/i)).toBeNull();
  });

  it("App.tsx keys the route boundary by route (source pin, route-titles-sync style)", async () => {
    // The unit harness above pins the MECHANISM; this pin keeps the
    // production wiring honest: renderRoute must key the ErrorBoundary
    // by the current route, or one caught error poisons every
    // following route until reload (installed witness, build 9f2d229).
    const fs = await import("node:fs");
    const app = fs.readFileSync("src/App.tsx", "utf8");
    expect(app).toMatch(/<ErrorBoundary key=\{route\}>/);
  });
});
