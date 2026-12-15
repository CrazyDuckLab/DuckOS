/**
 * DuckOS V1 — Logs page (P083) contract.
 *
 * Pins the bounded snapshot workflow: capture buttons per wired kind,
 * stored jobs listed with status, honest refusal for unwired kinds,
 * and the output viewer rendering the sanitized lines.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { LogsPage } from "../pages/LogsPage";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P083",
  name: "Logs / Live Tail",
  route: "/diagnostics/logs",
  section: "logs",
  icon: "logs",
  question: "What does the journal say?",
  implemented: true,
  features: "bounded journal snapshots",
  packages: "agent",
  columns: "Job; kind; status",
  filters: "kind",
  risk: "I",
  dependencies: "agent",
  runtime: "journalctl through the agent",
  diagnostics: "Doctor",
  easyHint: "Read the logs.",
};

const JOBS: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    version: 1,
    jobs: [
      {
        id: "run-dns-trace-1700000000000",
        kind: "dns-trace",
        status: "succeeded",
        startedAt: "2026-10-30T13:00:00Z",
        outputLines: ["Oct 30 13:00:00 dnsmasq[1]: query nas.home"],
      },
    ],
  },
};

class LogsClient extends APIClient {
  runs: string[] = [];
  runResult: FetchResult<unknown> = {
    ok: true,
    age: 0,
    data: { id: "run-new", status: "succeeded" },
  };
  constructor(private payload: FetchResult<unknown> = JOBS) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchDiagJobs(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.payload);
  }
  runDiagJob(kind: string): Promise<FetchResult<unknown>> {
    this.runs.push(kind);
    return Promise.resolve(this.runResult);
  }
}

describe("Logs page (P083)", () => {
  it("lists stored jobs and opens the sanitized output", async () => {
    const view = render(
      <LogsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={new LogsClient()}
      />,
    );
    expect(await view.findByText("run-dns-trace-1700000000000")).toBeTruthy();
    fireEvent.click(view.getByTestId("logs-view-run-dns-trace-1700000000000"));
    const output = view.getByTestId("logs-output");
    expect(output.textContent).toContain("query nas.home");
  });

  it("runs a snapshot kind and refreshes", async () => {
    const client = new LogsClient();
    const view = render(
      <LogsPage page={PAGE} bundle={messages.en as Messages} client={client} />,
    );
    const button = await view.findByTestId("logs-run-log-snapshot");
    fireEvent.click(button);
    await waitFor(() => {
      expect(client.runs).toEqual(["log-snapshot"]);
    });
    expect(view.getByText("Snapshot log-snapshot captured.")).toBeTruthy();
  });

  it("surfaces refusals verbatim", async () => {
    const client = new LogsClient();
    client.runResult = {
      ok: false,
      reason: "failed",
      message: "diagjob: kind dns-trace is not wired to an executor yet",
      status: 502,
    };
    const view = render(
      <LogsPage page={PAGE} bundle={messages.en as Messages} client={client} />,
    );
    fireEvent.click(await view.findByTestId("logs-run-dns-trace"));
    await waitFor(() => {
      expect(
        view.getByText(
          "Run refused: diagjob: kind dns-trace is not wired to an executor yet",
        ),
      ).toBeTruthy();
    });
    // The three capture buttons exist; other kinds are not offered.
    expect(view.getByTestId("logs-run-firewall-log")).toBeTruthy();
    expect(view.queryByTestId("logs-run-wifi-survey")).toBeNull();
  });
});
