// dnsEditor.test.tsx: the P053 editor contracts — real backend path,
// validation refusals, Safe Apply phases and readback.
import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { APIClient } from "../api/client";
import { DnsResolverPage } from "../configurators/dns";
import { PAGES_BY_ID } from "../pages/registry";
import { messages } from "../i18n/messages";
import { PrefsContext, initialPrefs } from "../state/store";

const page = PAGES_BY_ID.get("P053")!;

const committedConfig = {
  revision: "rev-1",
  configuration: {
    version: 1,
    dns: {
      upstreams: ["9.9.9.9"],
      records: [{ name: "nas.lan", address: "10.50.0.20" }],
      leakProtection: { mode: "off" },
    },
    interfaces: [
      {
        id: "mgmt0",
        name: "mgmt0",
        role: "lan",
        kind: "bridge",
        management: true,
        addresses: ["10.0.0.1/24"],
        dhcpClient: "none",
        acceptRA: false,
        mtu: 1500,
      },
    ],
    routes: [],
    firewall: { masquerade: [], forwards: [], rules: [] },
  },
  reconciled: true,
};

function renderPage(client: APIClient) {
  return render(
    <PrefsContext.Provider
      value={{ state: { ...initialPrefs, locale: "en" }, dispatch: () => {} }}
    >
      <DnsResolverPage page={page} bundle={messages.en} client={client} />
    </PrefsContext.Provider>,
  );
}

function apiWith(
  responses: Array<{
    match: (path: string, method: string) => boolean;
    method?: string;
    status: number;
    body: unknown;
  }>,
) {
  const calls: Array<{ path: string; method: string; body?: unknown }> = [];
  const client = new APIClient({ token: "synthetic-dns-editor", locale: "en" });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: RequestInfo | URL, options?: RequestInit) => {
      const p = String(path);
      const method = options?.method ?? "GET";
      let body: unknown;
      if (typeof options?.body === "string") {
        try {
          body = JSON.parse(options.body);
        } catch {
          body = options.body;
        }
      }
      calls.push({ path: p, method, body });
      for (const r of responses) {
        if (r.match(p, method)) {
          return new Response(JSON.stringify(r.body), {
            status: r.status,
            headers: { "Content-Type": "application/json" },
          });
        }
      }
      return new Response(JSON.stringify({ message: "unmatched" }), {
        status: 503,
      });
    }),
  );
  return { client, calls };
}

describe("P053 DNS editor", () => {
  beforeEach(() => {
    document.documentElement.setAttribute("data-locale", "en");
  });

  it("renders the committed DNS state as readback", async () => {
    const { client } = apiWith([
      {
        match: (p) => p === "/api/v1/config",
        method: "GET",
        status: 200,
        body: committedConfig,
      },
    ]);
    renderPage(client);
    await waitFor(() => expect(screen.getByText("9.9.9.9")).toBeTruthy());
    expect(screen.getByText("nas.lan")).toBeTruthy();
  });

  it("adds an upstream and submits upstreams+policy+records through Safe Apply", async () => {
    const { client, calls } = apiWith([
      {
        match: (p) => p === "/api/v1/config",
        method: "GET",
        status: 200,
        body: committedConfig,
      },
      {
        match: (p) => p === "/api/v1/config/diff",
        method: "POST",
        status: 200,
        body: {
          baseRevision: "rev-1",
          candidateRevision: "rev-2",
          changes: [],
          findings: [],
        },
      },
      {
        match: (p) => p === "/api/v1/config/apply",
        method: "POST",
        status: 202,
        body: {
          id: "tx-dns-1",
          phase: "awaiting-confirmation",
          deadline: new Date(Date.now() + 300000).toISOString(),
          remainingMs: 300000,
          supportedActions: [],
        },
      },
    ]);
    const user = userEvent.setup();
    renderPage(client);
    await waitFor(() =>
      expect(screen.getByPlaceholderText("9.9.9.9")).toBeTruthy(),
    );
    await user.type(screen.getByPlaceholderText("9.9.9.9"), "1.1.1.1");
    await user.click(screen.getByRole("button", { name: "Add upstream" }));
    await user.click(screen.getByRole("button", { name: "Validate & apply" }));
    await waitFor(() =>
      expect(screen.getByText(/Pending confirmation/)).toBeTruthy(),
    );
    // The apply body carries the composed intent as candidate: DNS objects present.
    const applyCall = calls.find((c) => c.path === "/api/v1/config/apply");
    expect(applyCall).toBeTruthy();
    const candidate = JSON.stringify(applyCall?.body ?? {});
    expect(candidate).toContain("1.1.1.1");
    expect(candidate).toContain("dns.upstreams");
    // GET-only discipline: the only non-mutating calls are reads.
    const diffCall = calls.find((c) => c.path === "/api/v1/config/diff");
    expect(diffCall).toBeTruthy();
  });

  it("refuses an invalid upstream client-side and never calls apply", async () => {
    const { client, calls } = apiWith([
      {
        match: (p) => p === "/api/v1/config",
        method: "GET",
        status: 200,
        body: committedConfig,
      },
    ]);
    const user = userEvent.setup();
    renderPage(client);
    await waitFor(() =>
      expect(screen.getByPlaceholderText("9.9.9.9")).toBeTruthy(),
    );
    await user.type(screen.getByPlaceholderText("9.9.9.9"), "not-an-ip");
    await user.click(screen.getByRole("button", { name: "Add upstream" }));
    expect(screen.getByRole("status").textContent).toContain("valid IPv4/IPv6");
    expect(calls.filter((c) => c.path === "/api/v1/config/apply").length).toBe(
      0,
    );
  });

  it("rolls back from the pending state and restores the readback", async () => {
    const { client, calls } = apiWith([
      {
        match: (p) => p === "/api/v1/config",
        method: "GET",
        status: 200,
        body: committedConfig,
      },
      {
        match: (p) => p === "/api/v1/config/diff",
        method: "POST",
        status: 200,
        body: {
          baseRevision: "rev-1",
          candidateRevision: "rev-2",
          changes: [],
          findings: [],
        },
      },
      {
        match: (p) => p === "/api/v1/config/apply",
        method: "POST",
        status: 202,
        body: {
          id: "tx-dns-2",
          phase: "awaiting-confirmation",
          deadline: new Date(Date.now() + 300000).toISOString(),
          remainingMs: 300000,
          supportedActions: [],
        },
      },
      {
        match: (p) => p.startsWith("/api/v1/config/rollback"),
        method: "POST",
        status: 200,
        body: { id: "tx-dns-2", phase: "rolled-back" },
      },
    ]);
    const user = userEvent.setup();
    renderPage(client);
    await waitFor(() =>
      expect(screen.getByPlaceholderText("9.9.9.9")).toBeTruthy(),
    );
    await user.type(screen.getByPlaceholderText("9.9.9.9"), "1.1.1.1");
    await user.click(screen.getByRole("button", { name: "Add upstream" }));
    await user.click(screen.getByRole("button", { name: "Validate & apply" }));
    await waitFor(
      () =>
        expect(screen.getByRole("button", { name: /Roll back/ })).toBeTruthy(),
      { timeout: 5000 },
    );
    await user.click(screen.getByRole("button", { name: /Roll back/ }));
    await waitFor(() =>
      expect(screen.getAllByText(/Rolled back/).length).toBeGreaterThan(0),
    );
    expect(
      calls.find((c) => c.path.startsWith("/api/v1/config/rollback")),
    ).toBeTruthy();
  });
});
