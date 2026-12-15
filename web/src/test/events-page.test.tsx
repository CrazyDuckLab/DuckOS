/**
 * DuckOS V1 — Events / Network Timeline (P084) page contract.
 *
 * Pins the descending merge of the real journals: config revisions
 * and apply outcomes from the config status, diagnostics runs from
 * the agent store, honest empty state, and no fabricated entries.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient, type ConfigStatus, type FetchResult } from "../api/client";
import { EventsPage } from "../pages/EventsPage";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P084",
  name: "Events / Network Timeline",
  route: "/diagnostics/events",
  section: "logs",
  icon: "events",
  question: "What happened, and when?",
  implemented: true,
  features: "descending merge",
  packages: "agent",
  columns: "When; source; kind",
  filters: "n",
  risk: "I",
  dependencies: "agent",
  runtime: "journal projection",
  diagnostics: "Doctor",
  easyHint: "See what happened.",
};

const CFG: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    current: { id: "rev-42", createdAt: "2026-10-30T18:00:00Z" },
    history: [
      { id: "rev-42", createdAt: "2026-10-30T18:00:00Z" },
      { id: "rev-41", createdAt: "2026-10-30T12:30:00Z" },
    ],
    outcomes: [
      {
        transactionId: "tx-a646a59b",
        result: "committed",
        completedAt: "2026-10-30T18:00:05Z",
      },
    ],
  },
};

const JOBS: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    jobs: [
      {
        id: "run-log-snapshot-1",
        kind: "log-snapshot",
        status: "succeeded",
        startedAt: "2026-10-30T20:15:00Z",
      },
    ],
  },
};

class EventsClient extends APIClient {
  constructor(
    private cfg: FetchResult<unknown>,
    private jobs: FetchResult<unknown>,
  ) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchConfigStatus(): Promise<FetchResult<ConfigStatus>> {
    return Promise.resolve(this.cfg as FetchResult<ConfigStatus>);
  }
  fetchDiagJobs(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.jobs);
  }
}

describe("Events page (P084)", () => {
  it("merges journals in descending order with source labels", async () => {
    const view = render(
      <EventsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={new EventsClient(CFG, JOBS)}
      />,
    );
    await waitFor(() => {
      expect(view.getByTestId("event-0").textContent).toContain("log-snapshot");
    });
    // Newest first: diag run at 20:15 outranks the 18:00 apply.
    expect(view.getByTestId("event-1").textContent).toContain("tx-a646a59b");
    expect(view.getByTestId("event-3").textContent).toContain("rev-41");
    expect(view.getByText("committed")).toBeTruthy();
    expect(view.getByText("succeeded")).toBeTruthy();
  });

  it("is honest when the journals are empty", async () => {
    const view = render(
      <EventsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={
          new EventsClient(
            {
              ok: true,
              age: 0,
              data: { current: {}, history: [], outcomes: [] },
            },
            { ok: true, age: 0, data: { jobs: [] } },
          )
        }
      />,
    );
    await waitFor(() => {
      expect(
        view.getByText("No timestamped events in the journals yet."),
      ).toBeTruthy();
    });
  });

  it("shows the error state when the config journal is unavailable", async () => {
    const view = render(
      <EventsPage
        page={PAGE}
        bundle={messages.en as Messages}
        client={
          new EventsClient(
            {
              ok: false,
              reason: "failed",
              message: "journal unavailable",
              status: 503,
            },
            { ok: true, age: 0, data: { jobs: [] } },
          )
        }
      />,
    );
    await waitFor(() => {
      expect(view.getByText(/journal unavailable/)).toBeTruthy();
    });
  });
});
