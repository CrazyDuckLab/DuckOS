import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { AppShell } from "../shell/AppShell";
import { APIClient } from "../api/client";

beforeEach(() => window.localStorage.clear());

function mount(route?: string) {
  const client = new APIClient({
    token: "synthetic-navigation-test",
    locale: "en",
  });
  vi.spyOn(client, "fetchHealth").mockResolvedValue({
    ok: true,
    data: { status: "ok", schemaVersion: "1" },
    age: 0,
  });
  vi.spyOn(client, "fetchOverview").mockResolvedValue({
    ok: false,
    reason: "network",
    message: "unavailable in this navigation fixture",
  });
  vi.spyOn(client, "fetchDoctor").mockResolvedValue({
    ok: false,
    reason: "network",
    message: "unavailable in this navigation fixture",
  });
  const navigate = vi.fn();
  const view = render(
    <AppShell client={client} navigate={navigate} route={route} />,
  );
  return { ...view, navigate };
}

it("brand opens Dashboard and durably collapses groups even on Dashboard", async () => {
  const { container, navigate } = mount();
  const groups = container.querySelectorAll<HTMLButtonElement>(
    ".duck-rail-group-label",
  );
  fireEvent.click(groups[0]);
  fireEvent.click(groups[1]);
  expect(groups[0]).toHaveAttribute("aria-expanded", "true");
  fireEvent.click(screen.getByRole("link", { name: "DuckOS home" }));
  expect(navigate).toHaveBeenCalledWith("/system/overview");
  await waitFor(() => {
    for (const group of groups)
      expect(group).toHaveAttribute("aria-expanded", "false");
  });
  expect(localStorage.getItem("duckos.rail.expanded.v2")).toBe("{}");
  fireEvent.click(groups[0]);
  expect(groups[0]).toHaveAttribute("aria-expanded", "true");
});

it("selecting a drawer route closes the drawer and preserves manual groups", () => {
  const { container, navigate } = mount();
  const group = container.querySelector<HTMLButtonElement>(
    ".duck-rail-group-label",
  )!;
  fireEvent.click(
    container.querySelector<HTMLButtonElement>(".duck-menu-btn")!,
  );
  fireEvent.click(group);
  const route = container.querySelector<HTMLButtonElement>(".duck-rail-item")!;
  fireEvent.click(route);
  expect(navigate).toHaveBeenCalled();
  expect(container.querySelector(".duck-shell")).not.toHaveAttribute(
    "data-sidebar",
  );
  expect(group).toHaveAttribute("aria-expanded", "true");
});

it("clicking an already-open group in icon rail opens its visible content", () => {
  const { container } = mount();
  const group = container.querySelector<HTMLButtonElement>(
    ".duck-rail-group-label",
  )!;
  fireEvent.click(group);
  fireEvent.click(
    container.querySelector<HTMLButtonElement>(".duck-rail-collapse")!,
  );
  fireEvent.click(group);
  expect(group).toHaveAttribute("aria-expanded", "true");
  expect(container.querySelector(".duck-rail")).toHaveAttribute(
    "data-collapsed",
    "false",
  );
});

it("breadcrumb resolves the shared VPN group instead of leaking a translation key", () => {
  const { container } = mount("/tunnels/xray/profiles");
  expect(container.querySelector(".duck-pagebar-crumb")).toHaveTextContent(
    "VPN",
  );
  expect(container.querySelector(".duck-pagebar-crumb")).not.toHaveTextContent(
    "rail.tunnels",
  );
});
