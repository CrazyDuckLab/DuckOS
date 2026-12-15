/**
 * DuckOS V1 — Watchdog safe-mode exit (operator surface).
 *
 * Pins the System Overview safe-mode banner behavior:
 *   - the exit action exists ONLY while safe mode is engaged;
 *   - exit requires an explicit second (confirm) click before any
 *     POST leaves the browser;
 *   - a successful exit re-reads the watchdog report, so the
 *     banner reflects the agent's actual state (and disappears
 *     once safe mode is off);
 *   - a failed exit keeps the banner and surfaces the honest
 *     failure message from the API.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { SystemOverviewV2 } from "../pages/SystemOverviewV2";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";
import type { Overview } from "../../../shared/api/types";

const SYSTEM_PAGE: PageMeta = {
  id: "P091",
  name: "System Overview",
  route: "/system/overview",
  section: "system",
  icon: "overview",
  question: "What is failing now, what still works?",
  implemented: true,
  features: "system overview",
  packages: "overview",
  columns: "Section; status",
  filters: "category",
  risk: "I",
  dependencies: "overview",
  runtime: "system overview shows observation summary",
  diagnostics: "Doctor",
  easyHint: "Current system state at a glance.",
  easyName: "System Overview",
};

const WATCHDOG_SAFE: FetchResult<unknown> = {
  ok: true,
  data: { safeMode: true },
  age: 0,
};
const WATCHDOG_CLEAR: FetchResult<unknown> = {
  ok: true,
  data: { safeMode: false },
  age: 0,
};

class SafeModeClient extends APIClient {
  exitCalls = 0;
  exitResult: FetchResult<unknown> = {
    ok: true,
    data: { status: "ok" },
    age: 0,
  };
  private reads: FetchResult<unknown>[];
  private read = 0;
  constructor(reads: FetchResult<unknown>[]) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
    this.reads = reads;
  }
  fetchOverview(): Promise<FetchResult<Overview>> {
    return Promise.resolve({
      ok: false,
      reason: "failed",
      message: "offline",
      status: 503,
    });
  }
  fetchDoctor(): Promise<FetchResult<unknown>> {
    return Promise.resolve({ ok: true, data: { findings: [] }, age: 0 });
  }
  fetchHistory(): Promise<FetchResult<unknown>> {
    return Promise.resolve({
      ok: false,
      reason: "failed",
      message: "offline",
      status: 503,
    });
  }
  fetchWatchdog(): Promise<FetchResult<unknown>> {
    const v = this.reads[Math.min(this.read, this.reads.length - 1)];
    this.read += 1;
    return Promise.resolve(v);
  }
  fetchDhcpLeases(): Promise<FetchResult<unknown>> {
    return Promise.resolve({
      ok: false,
      reason: "failed",
      message: "offline",
      status: 503,
    });
  }
  exitWatchdogSafeMode(): Promise<FetchResult<unknown>> {
    this.exitCalls += 1;
    return Promise.resolve(this.exitResult);
  }
}

function renderOverview(client: APIClient) {
  return render(
    <SystemOverviewV2
      page={SYSTEM_PAGE}
      bundle={messages.en as Messages}
      navigate={() => {}}
      client={client}
    />,
  );
}

describe("System Overview safe-mode exit", () => {
  it("offers the exit action only while safe mode is engaged", async () => {
    const safe = renderOverview(new SafeModeClient([WATCHDOG_SAFE]));
    expect(await safe.findByTestId("safe-mode-exit")).toBeTruthy();
    safe.unmount();

    const clear = renderOverview(new SafeModeClient([WATCHDOG_CLEAR]));
    await waitFor(() => {
      expect(clear.queryByTestId("safe-mode-exit")).toBeNull();
    });
  });

  it("requires an explicit confirm click, then POSTs once and refreshes", async () => {
    const client = new SafeModeClient([WATCHDOG_SAFE, WATCHDOG_CLEAR]);
    const view = renderOverview(client);
    const button = await view.findByTestId("safe-mode-exit");
    fireEvent.click(button);
    expect(client.exitCalls).toBe(0);
    expect(view.getByTestId("safe-mode-exit").textContent).toContain(
      "Confirm: exit safe mode",
    );
    fireEvent.click(view.getByTestId("safe-mode-exit"));
    expect(client.exitCalls).toBe(1);
    await waitFor(() => {
      expect(view.queryByTestId("safe-mode-exit")).toBeNull();
    });
  });

  it("keeps the banner and reports the failure honestly", async () => {
    const client = new SafeModeClient([WATCHDOG_SAFE]);
    client.exitResult = {
      ok: false,
      reason: "failed",
      message: "watchdog persist failed",
      status: 503,
    };
    const view = renderOverview(client);
    const button = await view.findByTestId("safe-mode-exit");
    fireEvent.click(button);
    fireEvent.click(view.getByTestId("safe-mode-exit"));
    const error = await view.findByTestId("safe-mode-exit-error");
    expect(error.textContent).toContain("Exiting safe mode failed.");
    expect(error.textContent).toContain("watchdog persist failed");
    expect(view.queryByTestId("safe-mode-exit")).toBeTruthy();
    expect(client.exitCalls).toBe(1);
  });
});
