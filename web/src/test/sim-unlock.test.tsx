/**
 * DuckOS V1 — SIM unlock (ModemManager D-Bus transport) UI.
 *
 * Pins the Modems page unlock panel: the PIN/PUK form appears only
 * while the SIM is actually locked, inputs stay disabled until the
 * digits are complete, and the unlock POST rides the request body —
 * the secret never appears in a URL or a note.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { ModemsPage } from "../pages/Modems";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P020",
  name: "Cellular",
  route: "/wan/cellular",
  section: "wan",
  icon: "modem",
  question: "What is the radio doing right now?",
  implemented: true,
  features: "status; plan; transactions; SIM unlock",
  packages: "agent cellular",
  columns: "Modem; state; signal",
  filters: "modem",
  risk: "C",
  dependencies: "agent.cellular",
  runtime: "status per ModemManager",
  diagnostics: "Doctor",
  easyHint: "Cellular WAN status and control.",
};

function statusPayload(simState: string): FetchResult<unknown> {
  return {
    ok: true,
    age: 0,
    data: {
      schemaVersion: "1",
      supported: true,
      state: "idle",
      sim: { present: true, state: simState },
    },
  };
}

class UnlockClient extends APIClient {
  pinCalls: string[] = [];
  pukCalls: string[][] = [];
  pinResult: FetchResult<unknown> = {
    ok: true,
    data: { status: "unlock-accepted" },
    age: 0,
  };
  constructor(private simState: string) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchModems(): Promise<FetchResult<unknown>> {
    return Promise.resolve({
      ok: true,
      age: 0,
      data: { schemaVersion: "1", supported: false, modems: [] },
    });
  }
  fetchCellular(): Promise<FetchResult<unknown>> {
    return Promise.resolve(statusPayload(this.simState));
  }
  fetchCellularPlan(): Promise<FetchResult<unknown>> {
    return Promise.resolve({
      ok: false,
      reason: "failed",
      message: "no plan",
      status: 404,
    });
  }
  unlockSimPin(pin: string) {
    this.pinCalls.push(pin);
    return Promise.resolve(this.pinResult);
  }
  unlockSimPuk(puk: string, newPin: string): Promise<FetchResult<unknown>> {
    this.pukCalls.push([puk, newPin]);
    return Promise.resolve({
      ok: true,
      data: { status: "unlock-accepted" },
      age: 0,
    });
  }
}

function renderModems(client: APIClient) {
  return render(
    <ModemsPage page={PAGE} bundle={messages.en as Messages} client={client} />,
  );
}

describe("SIM unlock panel", () => {
  it("shows the PIN form only while pin-locked and posts the PIN", async () => {
    const client = new UnlockClient("pin-locked");
    const view = renderModems(client);
    const input = await view.findByTestId("sim-pin-input");
    const button = view.getByTestId("sim-pin-unlock");
    // Incomplete PIN keeps the action disabled.
    fireEvent.change(input, { target: { value: "12" } });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(input, { target: { value: "4321" } });
    expect((button as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(button);
    await waitFor(() => {
      expect(client.pinCalls).toEqual(["4321"]);
    });
  });

  it("shows the PUK form only while puk-locked", async () => {
    const client = new UnlockClient("puk-locked");
    const view = renderModems(client);
    const puk = await view.findByTestId("sim-puk-input");
    fireEvent.change(puk, { target: { value: "12345678" } });
    fireEvent.change(view.getByTestId("sim-newpin-input"), {
      target: { value: "9876" },
    });
    fireEvent.click(view.getByTestId("sim-puk-unlock"));
    await waitFor(() => {
      expect(client.pukCalls).toEqual([["12345678", "9876"]]);
    });
    expect(view.queryByTestId("sim-pin-input")).toBeNull();
  });

  it("offers no unlock form when the SIM is ready", async () => {
    const client = new UnlockClient("ready");
    const view = renderModems(client);
    await waitFor(() => {
      expect(view.queryByTestId("sim-pin-input")).toBeNull();
    });
    expect(view.queryByTestId("sim-puk-input")).toBeNull();
  });

  it("surfaces the transport's secret-free refusal reason", async () => {
    const client = new UnlockClient("pin-locked");
    client.pinResult = {
      ok: false,
      reason: "failed",
      message: "unlock refused",
      status: 422,
    };
    const view = renderModems(client);
    const input = await view.findByTestId("sim-pin-input");
    fireEvent.change(input, { target: { value: "0000" } });
    fireEvent.click(view.getByTestId("sim-pin-unlock"));
    await waitFor(() => {
      expect(view.getByText(/Unlock refused\./)).toBeTruthy();
    });
    // The PIN itself must not appear anywhere in the rendered note.
    expect(view.queryByText(/0000/)).toBeNull();
  });
});
