/**
 * DuckOS V1 — Explain Why / What-if (P086) page contract.
 *
 * Pins the honest path-chain rendering: form gating, the verdict
 * banner with the agent's own summary, hop rows with evidence and
 * decisions, and the honest error state when the agent refuses.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { ExplainPage } from "../pages/Explain";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P086",
  name: "Explain Why / What-if",
  route: "/diagnostics/explain",
  section: "logs",
  icon: "explain",
  question: "Why does this path work or fail?",
  implemented: true,
  features: "real path-chain",
  packages: "agent",
  columns: "Stage; evidence; decision",
  filters: "n",
  risk: "I",
  dependencies: "agent",
  runtime: "agent path engine",
  diagnostics: "Doctor",
  easyHint: "Ask why a path works.",
};

const CHAIN: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    schemaVersion: "1",
    at: "2026-10-30T03:00:00Z",
    source: { address: "127.0.0.1" },
    destination: { address: "10.0.0.40" },
    verdict: "deny",
    summary: "denied by firewall",
    hops: [
      {
        kind: "interface",
        label: "lo",
        evidence: "observed",
        decision: "allow",
        detail: { address: "127.0.0.1" },
      },
      {
        kind: "firewall",
        label: "nftables",
        evidence: "configured",
        decision: "deny",
        reason: "no matching allow rule",
      },
    ],
  },
};

class ExplainClient extends APIClient {
  asks: Array<[string, string]> = [];
  constructor(private payload: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  explainPath(src: string, dst: string): Promise<FetchResult<unknown>> {
    this.asks.push([src, dst]);
    return Promise.resolve(this.payload);
  }
}

describe("Explain page (P086)", () => {
  it("gates the question until the endpoints are plausible", async () => {
    const client = new ExplainClient(CHAIN);
    const view = render(
      <ExplainPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={client}
      />,
    );
    const ask = view.getByTestId("explain-ask");
    expect((ask as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Source address"), {
      target: { value: "10.0.0.50" },
    });
    expect((ask as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Destination"), {
      target: { value: "nas.home" },
    });
    expect((ask as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(ask);
    await waitFor(() => {
      expect(client.asks).toEqual([["10.0.0.50", "nas.home"]]);
    });
  });

  it("renders the verdict and the honest hop chain", async () => {
    const client = new ExplainClient(CHAIN);
    const view = render(
      <ExplainPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={client}
      />,
    );
    fireEvent.change(view.getByLabelText("Source address"), {
      target: { value: "127.0.0.1" },
    });
    fireEvent.change(view.getByLabelText("Destination"), {
      target: { value: "10.0.0.40" },
    });
    fireEvent.click(view.getByTestId("explain-ask"));
    const verdict = await view.findByTestId("explain-verdict");
    expect(verdict.textContent).toContain("denied by firewall");
    const hop = view.getByTestId("explain-hop-1");
    expect(hop.textContent).toContain("nftables");
    expect(hop.textContent).toContain("no matching allow rule");
    expect(view.getByText("observed")).toBeTruthy();
  });

  it("surfaces the agent's refusal honestly", async () => {
    const client = new ExplainClient({
      ok: false,
      reason: "failed",
      message: "explain: destination endpoint is invalid",
      status: 422,
    });
    const view = render(
      <ExplainPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={client}
      />,
    );
    fireEvent.change(view.getByLabelText("Source address"), {
      target: { value: "127.0.0.1" },
    });
    fireEvent.change(view.getByLabelText("Destination"), {
      target: { value: "10.0.0.40" },
    });
    fireEvent.click(view.getByTestId("explain-ask"));
    await waitFor(() => {
      expect(view.getByTestId("explain-error").textContent).toContain(
        "destination endpoint is invalid",
      );
    });
  });
});
