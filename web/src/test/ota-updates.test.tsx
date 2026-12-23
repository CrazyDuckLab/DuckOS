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
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { OtaUpdatesPage } from "../configurators/system";
import { messages } from "../i18n/messages";
import { updateMessages } from "../i18n/updates";
import { initialPrefs, PrefsContext } from "../state/store";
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
  ready: Awaited<ReturnType<APIClient["fetchReady"]>> = {
    ok: true,
    age: 0,
    data: {
      status: "ready",
      buildVersion: "2026.10",
      buildCommit: "a".repeat(40),
    },
  };
  constructor(public status: FetchResult<unknown> = STATUS) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchUpgrade(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.status);
  }
  fetchReady() {
    return Promise.resolve(this.ready);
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
    expect(view.getByText("2026.10")).toBeVisible();
    expect(view.getByText("a".repeat(40))).toBeVisible();
    expect(view.getByRole("link", { name: "GitHub Releases" })).toHaveAttribute(
      "href",
      "https://github.com/CrazyDuckLab/DuckOS/releases",
    );
    expect(
      view.getByText(/\.tar\.gz archives are for fresh installs/),
    ).toBeVisible();
  });

  it.each(["activate", "rollback"] as const)(
    "keeps %s pending after accepted and reads the new running build on refresh",
    async (action) => {
      const client = new OtaClient();
      client.activateResult = client.rollbackResult = {
        ok: true,
        data: { result: "accepted" },
        age: 0,
      };
      const view = renderOta(client);
      const button = await view.findByTestId("ota-" + action);
      fireEvent.click(button);
      fireEvent.click(button);
      const notice = await view.findByRole("status");
      expect(notice).toHaveAttribute("data-state", "warn");
      expect(notice).toHaveTextContent(
        action === "activate"
          ? "Activation request accepted."
          : "Rollback request accepted.",
      );
      expect(notice).toHaveTextContent(/sign in again/);
      expect(notice).not.toHaveTextContent(/health-verified|promoted back/);
      expect(button).toBeDisabled();
      const next = action === "activate" ? "2026.11" : "2026.09";
      client.status = {
        ok: true,
        age: 0,
        data: {
          healthy: true,
          currentRelease:
            action === "activate" ? "rel-2026.11-b" : "rel-2026.09-z",
          previousRelease: "rel-2026.10-a",
        },
      };
      client.ready = {
        ok: true,
        age: 0,
        data: {
          status: "ready",
          buildVersion: next,
          buildCommit: "b".repeat(40),
        },
      };
      const refresh = view.getByRole("button", { name: "Refresh status" });
      await waitFor(() => expect(refresh).toBeEnabled());
      fireEvent.click(refresh);
      expect(await view.findByText(next)).toBeVisible();
      expect(view.getByText("b".repeat(40))).toBeVisible();
      expect(view.queryByText("2026.10")).toBeNull();
      expect(view.queryByText(updateMessages.en.wait)).toBeNull();
      expect(view.getByText("health-passed")).toBeVisible();
      expect(client.activateCalls + client.rollbackCalls).toBe(1);
    },
  );

  it("keeps the acknowledgement and prompts for sign-in when restart expires the session", async () => {
    const client = new OtaClient();
    client.activateResult = { ok: true, data: { result: "accepted" }, age: 0 };
    const view = renderOta(client);
    const button = await view.findByTestId("ota-activate");
    client.status = client.ready = {
      ok: false,
      reason: "unauthorized",
      message: "unauthorized",
    };
    fireEvent.click(button);
    fireEvent.click(button);
    expect(await view.findByText(updateMessages.en.signIn)).toBeVisible();
    expect(view.getByText("Activation request accepted.")).toBeVisible();
    expect(
      view.queryByText("Candidate activated and health-verified."),
    ).toBeNull();
  });

  it("checks official release IDs against readiness when the supervisor omits currentVersion", async () => {
    const client = new OtaClient();
    client.status = {
      ok: true,
      age: 0,
      data: { currentRelease: "v1.0.4", healthy: true },
    };
    const view = renderOta(client);
    expect(await view.findByText("v1.0.4")).toBeVisible();
    expect(view.getByText("2026.10")).toBeVisible();
    expect(view.queryByText("health-passed")).toBeNull();
    expect(view.getByText("not verified")).toBeVisible();
  });

  it("does not confirm a transition when running and selected versions differ", async () => {
    const client = new OtaClient();
    const view = renderOta(client);
    const button = await view.findByTestId("ota-activate");
    client.activateResult = { ok: true, data: { result: "accepted" }, age: 0 };
    client.status = {
      ok: true,
      age: 0,
      data: {
        currentRelease: "rel-2026.11-b",
        currentVersion: "2026.11",
        healthy: true,
      },
    };
    fireEvent.click(button);
    fireEvent.click(button);
    expect(await view.findByText(updateMessages.en.wait)).toBeVisible();
    await waitFor(() =>
      expect(
        view.getByRole("button", { name: "Refresh status" }),
      ).toBeEnabled(),
    );
    expect(view.getByText("2026.10")).toBeVisible();
    expect(view.queryByText("health-passed")).toBeNull();
    expect(view.getByText(updateMessages.en.wait)).toBeVisible();
  });

  it("keeps the acknowledgement visible if the API goes offline during restart", async () => {
    const client = new OtaClient();
    const view = renderOta(client);
    const button = await view.findByTestId("ota-rollback");
    client.rollbackResult = { ok: true, age: 0, data: { result: "accepted" } };
    client.status = client.ready = {
      ok: false,
      reason: "network",
      message: "API offline",
    };
    fireEvent.click(button);
    fireEvent.click(button);
    expect(await view.findByText("API offline")).toBeVisible();
    expect(view.getByText(updateMessages.en.rollbackAccepted)).toBeVisible();
    expect(view.getByText(updateMessages.en.wait)).toBeVisible();
    expect(
      view.queryByText("Previous release promoted back to active."),
    ).toBeNull();
  });

  it("does not promote an unrecognized response to success", async () => {
    const client = new OtaClient();
    client.rollbackResult = { ok: true, age: 0, data: {} };
    const view = renderOta(client);
    const button = await view.findByTestId("ota-rollback");
    fireEvent.click(button);
    fireEvent.click(button);
    expect(await view.findByText(/result is unknown/)).toBeVisible();
    expect(
      view.queryByText("Previous release promoted back to active."),
    ).toBeNull();
  });

  it.each(["ru", "de", "es"] as const)(
    "explains pending work and upload requirements in %s",
    async (locale) => {
      const client = new OtaClient();
      client.rollbackResult = {
        ok: true,
        age: 0,
        data: { result: "accepted" },
      };
      const view = render(
        <PrefsContext.Provider
          value={{ state: { ...initialPrefs, locale }, dispatch: vi.fn() }}
        >
          <OtaUpdatesPage page={PAGE} bundle={messages.en} client={client} />
        </PrefsContext.Provider>,
      );
      const copy = updateMessages[locale];
      const button = await view.findByTestId("ota-rollback");
      expect(view.getByText(copy.guide)).toBeVisible();
      fireEvent.click(button);
      fireEvent.click(button);
      expect(await view.findByText(copy.wait)).toBeVisible();
      expect(view.getByText(copy.rollbackAccepted)).toBeVisible();
    },
  );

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
    for (const file of [
      new File(["archive"], "fresh.tar.gz"),
      { name: "oversized.duck", size: 48 * 1024 * 1024 },
    ]) {
      fireEvent.change(fileInput, { target: { files: [file] } });
      expect(view.getByText(/64 MiB/)).toBeVisible();
      expect(client.stageCalls).toBe(0);
    }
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
          "Signature verified. The package is staged and waiting for activation.",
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
