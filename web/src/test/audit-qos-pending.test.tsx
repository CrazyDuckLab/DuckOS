import { render } from "@testing-library/react";
import { expect, it } from "vitest";
import { APIClient, type FetchResult } from "../api/client";
import { messages } from "../i18n/messages";
import { QosSchedulePage } from "../pages/QosSchedule";
import { PAGES_BY_ID } from "../pages/registry";

class PendingClient extends APIClient {
  constructor() {
    super({ token: "synthetic-test", locale: "en" });
  }
  fetchQos(): Promise<FetchResult<unknown>> {
    return Promise.resolve({
      ok: true,
      age: 0,
      data: {
        topology: { schemaVersion: 1, shapers: [] },
        lastApply: 0,
        hasShapers: 0,
        pending: {
          awaitingConfirm: true,
          confirmDeadline: new Date(Date.now() + 60_000).toISOString(),
          steps: 1,
        },
      },
    });
  }
}
it("offers confirm on first pending QoS plan after page reload", async () => {
  const page = PAGES_BY_ID.get("P067");
  if (!page) throw new Error("QoS registry page missing");
  const view = render(
    <QosSchedulePage
      page={page}
      bundle={messages.en}
      client={new PendingClient()}
    />,
  );
  expect(
    await view.findByRole("button", { name: /confirm pending schedule/i }),
  ).toBeTruthy();
});
