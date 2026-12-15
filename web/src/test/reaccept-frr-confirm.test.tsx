import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { APIClient } from "../api/client";
import { ConfiguratorShell } from "../configurators/ConfiguratorShell";
import { BINDINGS } from "../configurators/intentBuilders";
import type { SafeApplyApi } from "../state/safeApply";

it("keeps the operator's confirmation reachable after an accepted BGP Apply", async () => {
  const client = new APIClient({ token: "fixture", locale: "en" });
  const methods: string[] = [];
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input), "http://localhost").pathname;
      methods.push((init?.method ?? "GET") + " " + path);
      if (path === "/api/v1/frr/apply") {
        return Response.json({
          transaction: { id: "frr-edit-1", phase: "awaiting-confirmation" },
        });
      }
      if (path === "/api/v1/frr") {
        return Response.json({
          config: { daemons: ["zebra", "bgpd"], bgp: [] },
        });
      }
      throw new Error("unexpected request " + path);
    },
  );
  const binding = BINDINGS["bgp.peer"]!;
  const action = async () => {
    const result = await binding.direct!.run(
      "create",
      "",
      {
        displayName: "edge",
        remoteAddr: "192.0.2.2",
        remoteAs: 65200,
        localAs: 65100,
        enabled: true,
      },
      client,
    );
    expect(result.ok).toBe(true);
    return result;
  };
  const api = {
    refreshStatus: vi.fn(),
    state: { phase: "idle" },
  } as unknown as SafeApplyApi;
  render(
    <ConfiguratorShell
      api={api}
      buildIntent={() => ({ objects: [] })}
      canApply
      actionTitle="BGP peer"
      form={null}
      onClose={() => {}}
      suppressSafeApply
      direct={{ label: "Validate & apply", action }}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Validate & apply" }));
  await waitFor(() => expect(methods).toContain("POST /api/v1/frr/apply"));
  expect(
    await screen.findByRole("button", { name: /^confirm\b/i }),
  ).toBeTruthy();
});
