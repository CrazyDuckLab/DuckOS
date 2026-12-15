import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { APIClient } from "../api/client";
import { EasyPublishPage } from "../pages/EasyV2";
import { messages } from "../i18n/messages";
import { PAGES_BY_ID } from "../pages/registry";

const prior = document.documentElement.dataset.locale;
afterEach(() => {
  cleanup();
  document.documentElement.dataset.locale = prior ?? "";
});
function open(wg: unknown, xray: unknown) {
  document.documentElement.dataset.locale = "ru";
  const client = {
    fetchWireguardServers: async () => wg,
    fetchXrayServers: async () => xray,
  } as unknown as APIClient;
  render(
    <EasyPublishPage
      client={client}
      page={PAGES_BY_ID.get("P098")!}
      navigate={vi.fn()}
      bundle={messages.ru}
    />,
  );
}
it("renders the installed WireGuard shape independently of an unavailable Xray catalog", async () => {
  open(
    {
      ok: true,
      data: [
        { id: "server-1", name: "Branch", interface: "wg0", listenPort: 51820 },
      ],
    },
    { ok: false, reason: "unavailable" },
  );
  expect(await screen.findByText("Branch")).toBeTruthy();
  expect(screen.getByText("Каталог недоступен")).toBeTruthy();
  expect(screen.queryByText("Профилей Xray нет")).toBeNull();
});
it("distinguishes an invalid response from zero servers, and renders native Xray names", async () => {
  open(
    { ok: true, data: {} },
    { ok: true, data: [{ id: "profile-1", name: "Office", port: 8976 }] },
  );
  expect(await screen.findByText("Office")).toBeTruthy();
  expect(screen.getByText("Каталог недоступен")).toBeTruthy();
  expect(screen.queryByText("VPN не настроен")).toBeNull();
});
it("keeps projected rows and reports an actual empty catalog", async () => {
  open(
    { ok: true, data: [{ ref: { id: "wg" }, displayName: "Projected" }] },
    { ok: true, data: [] },
  );
  expect(await screen.findByText("Projected")).toBeTruthy();
  expect(screen.getByText("Профилей Xray нет")).toBeTruthy();
});
