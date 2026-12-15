/**
 * DuckOS V1 — Network Tools (P088) page contract.
 *
 * Pins the tool runner UI: target gating, run through the agent,
 * inline output, honest refusals.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { NetToolsPage } from "../pages/NetTools";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P088",
  name: "Network Tools / Capture",
  route: "/diagnostics/tools",
  section: "logs",
  icon: "tools",
  question: "Can I reach this host?",
  implemented: true,
  features: "ping/dig/traceroute through the agent",
  packages: "agent",
  columns: "Tool; target; result",
  filters: "tool",
  risk: "C",
  dependencies: "agent",
  runtime: "bounded exec in the agent",
  diagnostics: "Doctor",
  easyHint: "Run a quick check.",
};

class ToolsClient extends APIClient {
  asks: Array<[string, string]> = [];
  result: FetchResult<unknown> = {
    ok: true,
    age: 0,
    data: {
      id: "tool-ping-1",
      status: "succeeded",
      outputLines: [
        "PING example.test: 56 bytes",
        "1 packets transmitted, 1 received",
      ],
    },
  };
  constructor() {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  runNetTool(tool: string, target: string): Promise<FetchResult<unknown>> {
    this.asks.push([tool, target]);
    return Promise.resolve(this.result);
  }
}

describe("Network Tools page (P088)", () => {
  it("gates the run until the target is canonical", async () => {
    const client = new ToolsClient();
    const view = render(
      <NetToolsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={client}
      />,
    );
    const run = view.getByTestId("nettools-run");
    expect((run as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Tool target"), {
      target: { value: "bad host!" },
    });
    expect(
      (view.getByTestId("nettools-run") as HTMLButtonElement).disabled,
    ).toBe(true);
    fireEvent.change(view.getByLabelText("Tool target"), {
      target: { value: "example.test" },
    });
    expect(
      (view.getByTestId("nettools-run") as HTMLButtonElement).disabled,
    ).toBe(false);
    fireEvent.click(run);
    await waitFor(() => {
      expect(client.asks).toEqual([["ping", "example.test"]]);
    });
    const output = view.getByTestId("nettools-output");
    expect(output.textContent).toContain("1 received");
  });

  it("surfaces refusals verbatim", async () => {
    const client = new ToolsClient();
    client.result = {
      ok: false,
      reason: "failed",
      message: "nettools: tool execution failed",
      status: 422,
    };
    const view = render(
      <NetToolsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={client}
      />,
    );
    fireEvent.change(view.getByLabelText("Tool target"), {
      target: { value: "example.test" },
    });
    fireEvent.click(view.getByTestId("nettools-run"));
    await waitFor(() => {
      expect(
        view.getByText("Refused: nettools: tool execution failed"),
      ).toBeTruthy();
    });
  });
});
