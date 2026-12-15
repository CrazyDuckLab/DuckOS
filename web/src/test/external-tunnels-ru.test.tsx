import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { messages } from "../i18n/messages";
import { ExternalTunnelsPage } from "../pages/ExternalTunnels";
import { PAGES_BY_ID } from "../pages/registry";

afterEach(() => {
  cleanup();
  document.documentElement.removeAttribute("data-locale");
});
function mount(data: unknown) {
  document.documentElement.setAttribute("data-locale", "ru");
  const client = new APIClient({ token: "fixture", locale: "ru" });
  vi.spyOn(client, "fetchExternalTunnels").mockResolvedValue({
    ok: true,
    data,
    age: 0,
  });
  return render(
    <ExternalTunnelsPage
      page={PAGES_BY_ID.get("P052")!}
      bundle={messages.en}
      client={client}
    />,
  );
}
const base = {
  schemaVersion: 1,
  supported: true,
  managedByDuckOS: false,
  kernelLinks: [],
  daemons: [],
};
it("renders the Russian question and empty state instead of the English banner", async () => {
  const { container } = mount(base);
  expect(screen.getByText("Какие сторонние туннели активны?")).toBeTruthy();
  expect(
    await screen.findByText("Сторонние службы не обнаружены."),
  ).toBeTruthy();
  expect(container.textContent).not.toMatch(
    /detected|tunnel daemons|wireguard-type|kernel links|Which non-native/i,
  );
});
it("distinguishes checked from installed and running on the real daemon schema", async () => {
  mount({
    ...base,
    daemons: [
      { name: "netbird", installed: false, running: false },
      { name: "tailscale", installed: true, running: true },
    ],
    kernelLinks: ["lab0"],
  });
  expect(await screen.findByText("NetBird")).toBeTruthy();
  for (const text of [
    "Tailscale",
    "Не установлена",
    "Не запущена",
    "Запущена",
    "lab0",
  ])
    expect(screen.getByText(text)).toBeTruthy();
  expect(
    screen.getByText("Установлено служб").parentElement?.textContent,
  ).toContain("1");
});
it("does not turn a successful but unrelated overview into a zero count", async () => {
  mount({ schemaVersion: "1", interfaces: [], system: {} });
  expect(await screen.findByText("Состояние туннелей неизвестно")).toBeTruthy();
  expect(screen.queryByText("Установлено служб")).toBeNull();
});
