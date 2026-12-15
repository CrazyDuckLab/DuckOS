import { expect, it, vi } from "vitest";
import { act, render, waitFor } from "@testing-library/react";
import { APIClient } from "../api/client";
import { PagesRouter } from "../pages/Router";
import { messages } from "../i18n/messages";
import { ALL_PAGES } from "../pages/registry";
import { PrefsContext, initialPrefs } from "../state/store";

for (const locale of ["en", "ru", "de", "es"] as const) {
  it(`Xray Center route reaches its real API client in ${locale}`, async () => {
    document.documentElement.setAttribute("data-locale", locale);
    const client = new APIClient({ token: "synthetic-route-test", locale });
    const requests = vi.fn(async (_path: string) => ({
      ok: false as const,
      reason: "forbidden" as const,
      message: "forbidden",
      status: 403,
    }));
    vi.spyOn(client, "fetch").mockImplementation(requests);
    render(
      <PagesRouter
        route="/tunnels/xray/profiles"
        navigate={() => {}}
        bundle={messages[locale]}
        client={client}
        token="synthetic-route-test"
      />,
    );
    await waitFor(() => expect(requests.mock.calls.length).toBeGreaterThan(0));
    const paths = requests.mock.calls.map((args) => String(args[0]));
    expect(paths.some((path) => path.startsWith("/api/v1/xray"))).toBe(true);
    expect(paths.some((path) => path.startsWith("/api/v1/objects"))).toBe(
      false,
    );
  });
}

it("Hardware route reads capabilities instead of rendering a design stub", async () => {
  document.documentElement.setAttribute("data-locale", "en");
  const client = new APIClient({ token: "synthetic-route-test", locale: "en" });
  const capabilities = vi.spyOn(client, "fetchCapabilities").mockResolvedValue({
    ok: false,
    reason: "missing",
    message: "unavailable",
  });
  render(
    <PagesRouter
      route="/system/hardware"
      navigate={() => {}}
      bundle={messages.en}
      client={client}
      token="synthetic-route-test"
    />,
  );
  await waitFor(() => expect(capabilities).toHaveBeenCalledOnce());
});

it("Multi-WAN route shows production unavailability and disables mutation", async () => {
  document.documentElement.setAttribute("data-locale", "en");
  const client = new APIClient({ token: "synthetic-route-test", locale: "en" });
  vi.spyOn(client, "fetchMultiwan").mockResolvedValue({
    ok: true,
    age: 0,
    data: {
      configurationAvailable: false,
      topology: { schemaVersion: "1", groups: [] },
      selections: {},
      health: {},
    },
  });
  const page = ALL_PAGES.find((page) => page.id === "P019")!;
  const view = render(
    <PagesRouter
      route={page.route}
      navigate={() => {}}
      bundle={messages.en}
      client={client}
      token="synthetic-route-test"
    />,
  );
  await waitFor(() =>
    expect(view.getByRole("button", { name: "Edit topology" })).toBeDisabled(),
  );
  expect(view.getByRole("status")).toHaveTextContent("Safe Apply");
});

for (const locale of ["en", "ru", "de", "es"] as const) {
  for (const page of ALL_PAGES) {
    it(`${page.id} renders an honest unavailable API state in ${locale}`, async () => {
      document.documentElement.setAttribute("data-locale", locale);
      const client = new APIClient({ token: "synthetic-route-test", locale });
      vi.spyOn(client, "fetch").mockResolvedValue({
        ok: false,
        reason: "missing",
        message: "API unavailable in route fixture",
        status: 503,
      });
      const request = vi.fn(
        async (_path?: RequestInfo | URL, _options?: RequestInit) =>
          new Response(JSON.stringify({ message: "unavailable" }), {
            status: 503,
          }),
      );
      vi.stubGlobal("fetch", request);
      let view: ReturnType<typeof render>;
      await act(async () => {
        view = render(
          <PrefsContext.Provider
            value={{ state: { ...initialPrefs, locale }, dispatch: () => {} }}
          >
            <PagesRouter
              route={page.route}
              navigate={() => {}}
              bundle={messages[locale]}
              client={client}
              token="synthetic-route-test"
            />
            ,
          </PrefsContext.Provider>,
        );
      });
      expect(view!.container.querySelector("h1, h2, h3")).not.toBeNull();
      // Visiting a page must not apply configuration or claim a write succeeded.
      for (const args of request.mock.calls) {
        expect((args[1] as RequestInit | undefined)?.method ?? "GET").toBe(
          "GET",
        );
      }
    });
  }
}
