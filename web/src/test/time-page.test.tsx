/**
 * DuckOS V1 — Time and Clock (P076) page contract.
 *
 * Pins the chronometry status projection and the validated apply
 * form: form gating, honest refusals, and the live readback after
 * success.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { TimePage } from "../pages/TimePage";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P076",
  name: "Time and Clock",
  route: "/system/time",
  section: "system",
  icon: "time",
  question: "Is the clock synchronized?",
  implemented: true,
  features: "timedatectl projection",
  packages: "agent",
  columns: "Field; value",
  filters: "n",
  risk: "C",
  dependencies: "agent",
  runtime: "timedatectl",
  diagnostics: "Doctor",
  easyHint: "Check the clock.",
};

const STATUS: FetchResult<unknown> = {
  ok: true,
  age: 0,
  data: {
    schemaVersion: 1,
    timezone: "Europe/Moscow",
    ntpActive: true,
    synchronized: true,
    ntpOk: true,
    servers: ["pool.debian.org", "pool.duckos.test"],
    managedServers: ["pool.duckos.test"],
    now: "2026-10-30T12:00:00Z",
  },
};

class TimeClient extends APIClient {
  applied: unknown[] = [];
  applyResult: FetchResult<unknown> = {
    ok: true,
    age: 0,
    data: { ok: true },
  };
  constructor(private payload: FetchResult<unknown> = STATUS) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchTime(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.payload);
  }
  applyTimeConfig(cfg: {
    timezone: string;
    ntp: boolean;
    servers: string[];
  }): Promise<FetchResult<unknown>> {
    this.applied.push(cfg);
    return Promise.resolve(this.applyResult);
  }
}

describe("Time page (P076)", () => {
  it("renders the chronometry status with the server list", async () => {
    const view = render(
      <TimePage
        page={PAGE}
        bundle={messages.en as Messages}
        client={new TimeClient()}
      />,
    );
    expect(await view.findByText("Europe/Moscow")).toBeTruthy();
    expect(view.getByText("synchronized")).toBeTruthy();
    expect(view.getByText(/pool.debian.org, pool.duckos.test/)).toBeTruthy();
  });

  it("gates the apply form and validates before POST", async () => {
    const client = new TimeClient();
    const view = render(
      <TimePage page={PAGE} bundle={messages.en as Messages} client={client} />,
    );
    const apply = await view.findByTestId("time-apply");
    expect((apply as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Timezone"), {
      target: { value: "no spaces allowed" },
    });
    expect((view.getByTestId("time-apply") as HTMLButtonElement).disabled).toBe(
      true,
    );
    fireEvent.change(view.getByLabelText("Timezone"), {
      target: { value: "Europe/Berlin" },
    });
    fireEvent.change(view.getByLabelText("NTP servers"), {
      target: { value: "pool.duckos.test" },
    });
    expect((view.getByTestId("time-apply") as HTMLButtonElement).disabled).toBe(
      false,
    );
    fireEvent.click(view.getByTestId("time-apply"));
    await waitFor(() => {
      expect(client.applied.length).toBe(1);
    });
    expect(client.applied[0]).toEqual({
      timezone: "Europe/Berlin",
      ntp: true,
      servers: ["pool.duckos.test"],
    });
    expect(
      view.getByText("Time configuration applied by the agent."),
    ).toBeTruthy();
  });

  it("surfaces the agent's refusal verbatim", async () => {
    const client = new TimeClient();
    client.applyResult = {
      ok: false,
      reason: "failed",
      message: "time: timezone is not present in the zone database",
      status: 422,
    };
    const view = render(
      <TimePage page={PAGE} bundle={messages.en as Messages} client={client} />,
    );
    fireEvent.change(await view.findByLabelText("Timezone"), {
      target: { value: "Europe/Berlin" },
    });
    fireEvent.change(view.getByLabelText("NTP servers"), {
      target: { value: "pool.duckos.test" },
    });
    fireEvent.click(view.getByTestId("time-apply"));
    await waitFor(() => {
      expect(
        view.getByText(
          "Refused: time: timezone is not present in the zone database",
        ),
      ).toBeTruthy();
    });
  });
});
