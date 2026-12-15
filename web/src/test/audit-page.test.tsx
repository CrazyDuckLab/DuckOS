/**
 * DuckOS V1 — Audit page (P085) over the real config journal.
 *
 * Pins the read-only contract: the page renders exactly what
 * /api/v1/config/status carries — current revision, bounded
 * revision history and safe-apply outcomes — and invents nothing:
 * no actor/reason attribution (the contract does not provide it),
 * honest empty states, honest failure states.
 */
import { describe, expect, it } from "vitest";
import { render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult, type ConfigStatus } from "../api/client";
import { AuditPage } from "../configurators/system";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P085",
  name: "Audit",
  route: "/diagnostics/audit",
  section: "logs",
  icon: "audit",
  question: "What changed, and which applies succeeded?",
  implemented: true,
  features: "current revision; bounded revision history; apply outcomes",
  packages: "agent config",
  columns: "Revision; outcome; when",
  filters: "kind",
  risk: "I",
  dependencies: "agent.config",
  runtime: "journal readback from the privileged agent",
  diagnostics: "Doctor",
  easyHint: "See the applied configuration history.",
};

function statusPayload(
  data: Record<string, unknown> | null,
): FetchResult<ConfigStatus> {
  if (data === null) {
    return {
      ok: false,
      reason: "failed",
      message: "Privileged Agent is unavailable.",
      status: 503,
    } as unknown as FetchResult<ConfigStatus>;
  }
  return {
    ok: true,
    age: 0,
    data: data as unknown as ConfigStatus,
  };
}

const FULL = statusPayload({
  current: { id: "rev-42", createdAt: "2026-10-29T18:00:00Z" },
  history: [
    { id: "rev-42", createdAt: "2026-10-29T18:00:00Z" },
    { id: "rev-41", createdAt: "2026-10-29T12:30:00Z" },
  ],
  outcomes: [
    {
      transactionId: "tx-a646a59b",
      result: "committed",
      completedAt: "2026-10-29T18:00:05Z",
    },
    {
      transactionId: "tx-ba480335",
      result: "rolled-back",
      completedAt: "2026-10-29T12:31:00Z",
    },
  ],
});

const EMPTY = statusPayload({ current: {}, history: [], outcomes: [] });

const UNAVAILABLE = statusPayload(null);

class AuditClient extends APIClient {
  constructor(private status: FetchResult<ConfigStatus>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchConfigStatus(): Promise<FetchResult<ConfigStatus>> {
    return Promise.resolve(this.status);
  }
}

function renderAudit(client: APIClient) {
  return render(
    <AuditPage page={PAGE} bundle={messages.en as Messages} client={client} />,
  );
}

describe("Audit page (P085)", () => {
  it("renders the journal readback without fabricating attribution", async () => {
    const view = renderAudit(new AuditClient(FULL));
    expect((await view.findAllByText("rev-42")).length).toBe(2);
    expect(view.getByText("rev-41")).toBeTruthy();
    expect(view.getByText("tx-a646a59b")).toBeTruthy();
    expect(view.getByText("committed")).toBeTruthy();
    expect(view.getByText("rolled-back")).toBeTruthy();
    // No fabricated actor/reason columns anywhere.
    const text = view.container.textContent ?? "";
    expect(text).not.toContain("actor");
    expect(text).not.toContain("reason");
  });

  it("shows honest empty states on a fresh installation", async () => {
    const view = renderAudit(new AuditClient(EMPTY));
    await waitFor(() => {
      expect(
        view.getAllByText("No prior revisions in the journal.").length,
      ).toBe(2);
    });
    expect(view.getAllByText("—").length).toBeGreaterThanOrEqual(2);
  });

  it("shows the error state when the agent is unavailable", async () => {
    const view = renderAudit(new AuditClient(UNAVAILABLE));
    await waitFor(() => {
      expect(view.getByText(/unavailable/i)).toBeTruthy();
    });
  });
});
