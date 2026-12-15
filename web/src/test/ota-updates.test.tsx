/**
 * DuckOS V1 — OTA updates page (P069) operator chain.
 *
 * Pins the real upgrade flow through /api/v1/upgrade*:
 *   - the status snapshot renders the orchestrator's actual
 *     current / candidate / previous releases and the honest
 *     health verdict (never invented "healthy");
 *   - activation requires an explicit confirm click before any
 *     POST leaves the browser;
 *   - refusals surface the agent's own reason verbatim (the
 *     activation health provider is fail-closed, so a refusal is
 *     an expected, honestly-reported outcome);
 *   - staging refuses to POST without release id/version/arch and
 *     uploads the package bytes as canonical base64;
 *   - rollback carries the operator-supplied reason.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { OtaUpdatesPage } from "../configurators/system";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P069",
  name: "Updates and Upgrades",
  route: "/system/updates",
  section: "system",
  icon: "updates",
  question: "Which updates are pending, and what does each change?",
  implemented: true,
  features: "status snapshot; signed-package staging; activation; rollback",
  packages: "agent upgrade",
  columns: "Release; size; impact",
  filters: "channel",
  risk: "I",
  dependencies: "agent.upgrade",
  runtime: "impact per the release manifest, not the running system",
  diagnostics: "Doctor; Restore log",
  easyHint: "Stage, then activate — with rollback.",
};

const STATUS: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    version: 1,
    currentRelease: "rel-2026.10-a",
    candidateRelease: "rel-2026.11-b",
    previousRelease: "rel-2026.09-z",
    healthcheck: "preflight-failed",
    healthy: false,
    notes: ["signature verified, health pending"],
  },
};

class OtaClient extends APIClient {
  activateCalls = 0;
  activateResult: FetchResult<unknown> = {
    ok: true,
    data: { result: "activated" },
    age: 0,
  };
  rollbackCalls = 0;
  rollbackPayload: unknown = null;
  rollbackResult: FetchResult<unknown> = {
    ok: true,
    data: { result: "rolled-back" },
    age: 0,
  };
  stageCalls = 0;
  stagePayload: unknown = null;
  stageResult: FetchResult<unknown> = {
    ok: true,
    data: { result: "staged" },
    age: 0,
  };
  constructor(private status: FetchResult<unknown> = STATUS) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchUpgrade(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.status);
  }
  upgradeActivate(): Promise<FetchResult<unknown>> {
    this.activateCalls += 1;
    return Promise.resolve(this.activateResult);
  }
  upgradeRollback(payload: unknown): Promise<FetchResult<unknown>> {
    this.rollbackCalls += 1;
    this.rollbackPayload = payload;
    return Promise.resolve(this.rollbackResult);
  }
  upgradeStage(payload: unknown): Promise<FetchResult<unknown>> {
    this.stageCalls += 1;
    this.stagePayload = payload;
    return Promise.resolve(this.stageResult);
  }
}

function renderOta(client: APIClient) {
  return render(
    <OtaUpdatesPage
      page={PAGE}
      bundle={messages.en as Messages}
      client={client}
    />,
  );
}

describe("OTA updates page", () => {
  it("renders the orchestrator snapshot without inventing health", async () => {
    const view = renderOta(new OtaClient());
    expect(await view.findByText("rel-2026.10-a")).toBeTruthy();
    expect(view.getByText("rel-2026.11-b")).toBeTruthy();
    expect(view.getByText("rel-2026.09-z")).toBeTruthy();
    expect(view.getByText("not verified")).toBeTruthy();
    expect(view.getByText("signature verified, health pending")).toBeTruthy();
    expect(view.queryByText("health-passed")).toBeNull();
  });

  it("activation requires an explicit confirm click, then POSTs once", async () => {
    const client = new OtaClient();
    const view = renderOta(client);
    const button = await view.findByTestId("ota-activate");
    fireEvent.click(button);
    expect(client.activateCalls).toBe(0);
    expect(view.getByTestId("ota-activate").textContent).toBe(
      "Confirm activation",
    );
    fireEvent.click(view.getByTestId("ota-activate"));
    expect(client.activateCalls).toBe(1);
    await waitFor(() => {
      expect(
        view.getByText("Candidate activated and health-verified."),
      ).toBeTruthy();
    });
  });

  it("surfaces the agent's refusal reason verbatim", async () => {
    const client = new OtaClient();
    client.activateResult = {
      ok: false,
      reason: "failed",
      message: "upgrade: runtime activation and health provider unavailable",
      status: 422,
    };
    const view = renderOta(client);
    fireEvent.click(await view.findByTestId("ota-activate"));
    fireEvent.click(view.getByTestId("ota-activate"));
    await waitFor(() => {
      expect(
        view.getByText(
          "Activation refused: upgrade: runtime activation and health provider unavailable",
        ),
      ).toBeTruthy();
    });
  });

  it("staging refuses to POST without release metadata, then uploads base64", async () => {
    const client = new OtaClient();
    const view = renderOta(client);
    const fileInput = (
      await view.findByText("Choose .duck package…")
    ).parentElement?.querySelector('input[type="file"]') as HTMLInputElement;
    expect(fileInput).toBeTruthy();
    fireEvent.change(fileInput, {
      target: { files: [new File([new Uint8Array([1, 2, 3])], "pkg.duck")] },
    });
    await waitFor(() => {
      expect(
        view.getByText(
          "Staging requires release id, version and architecture.",
        ),
      ).toBeTruthy();
    });
    expect(client.stageCalls).toBe(0);

    fireEvent.change(view.getByLabelText("Release id"), {
      target: { value: "rel-2026.11-b" },
    });
    fireEvent.change(view.getByLabelText("Release version"), {
      target: { value: "2026.11" },
    });
    fireEvent.change(view.getByLabelText("Release architecture"), {
      target: { value: "amd64" },
    });
    fireEvent.change(fileInput, {
      target: { files: [new File([new Uint8Array([1, 2, 3])], "pkg.duck")] },
    });
    await waitFor(() => {
      expect(client.stageCalls).toBe(1);
    });
    const payload = client.stagePayload as {
      payloadBase64: string;
      releaseId: string;
    };
    expect(payload.payloadBase64).toBe("AQID");
    expect(payload.releaseId).toBe("rel-2026.11-b");
    await waitFor(() => {
      expect(
        view.getByText(
          "Package staged. The orchestrator verified the signature before any disk write.",
        ),
      ).toBeTruthy();
    });
  });

  it("rollback confirms explicitly and carries the operator reason", async () => {
    const client = new OtaClient();
    const view = renderOta(client);
    fireEvent.change(await view.findByLabelText("Rollback reason"), {
      target: { value: "regression in 2026.11" },
    });
    fireEvent.click(view.getByTestId("ota-rollback"));
    expect(client.rollbackCalls).toBe(0);
    expect(view.getByTestId("ota-rollback").textContent).toBe(
      "Confirm rollback",
    );
    fireEvent.click(view.getByTestId("ota-rollback"));
    expect(client.rollbackCalls).toBe(1);
    expect(client.rollbackPayload).toEqual({ reason: "regression in 2026.11" });
    await waitFor(() => {
      expect(
        view.getByText("Previous release promoted back to active."),
      ).toBeTruthy();
    });
  });
});
