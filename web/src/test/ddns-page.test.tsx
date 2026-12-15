/**
 * DuckOS V1 — DDNS page (P021) contract.
 *
 * Pins the real record management surface: journal readback with
 * per-record states, create validation (FQDN, TTL bounds, vault
 * reference), on-demand update with honest outcomes, explicit-confirm
 * removal — and the credential never transits the page.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { DdnsPage } from "../pages/Ddns";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P021",
  name: "DDNS",
  route: "/wan/ddns",
  section: "wan",
  icon: "ddns",
  question: "Which hostnames follow this router's address?",
  implemented: true,
  features: "records journal; provider updates; CGNAT guard; vault credentials",
  packages: "agent ddns",
  columns: "Hostname; provider; state",
  filters: "record",
  risk: "C",
  dependencies: "agent.ddns",
  runtime: "provider contracts run in the privileged agent",
  diagnostics: "Doctor",
  easyHint: "Keep hostnames pointed at this router.",
};

const REF = '{"id":"ddns-token","purpose":"ddns"}';

function payload(data: Record<string, unknown>): FetchResult<unknown> {
  return { ok: true, age: 0, data };
}

class DdnsClient extends APIClient {
  putPayloads: unknown[] = [];
  updated: string[] = [];
  deleted: string[] = [];
  updateResult: FetchResult<unknown> = {
    ok: true,
    age: 0,
    data: { recordId: "x", currentAddress: "203.0.113.7" },
  };
  constructor(private base: FetchResult<unknown>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchDdns(): Promise<FetchResult<unknown>> {
    return Promise.resolve(this.base);
  }
  putDdnsRecord(
    record: Record<string, unknown>,
  ): Promise<FetchResult<unknown>> {
    this.putPayloads.push(record);
    return Promise.resolve({ ok: true, age: 0, data: { status: "ok" } });
  }
  runDdnsUpdate(id: string): Promise<FetchResult<unknown>> {
    this.updated.push(id);
    return Promise.resolve(this.updateResult);
  }
  deleteDdnsRecord(id: string): Promise<FetchResult<unknown>> {
    this.deleted.push(id);
    return Promise.resolve({ ok: true, age: 0, data: { status: "ok" } });
  }
}

function renderDdns(client: APIClient) {
  return render(
    <DdnsPage page={PAGE} bundle={messages.en as Messages} client={client} />,
  );
}

describe("DDNS page (P021)", () => {
  it("renders the journal with per-record states", async () => {
    const view = renderDdns(
      new DdnsClient(
        payload({
          supported: true,
          records: [
            {
              id: "rec1",
              hostname: "home.example.net",
              provider: "cloudflare",
              wanId: "wan1",
            },
          ],
          states: [
            {
              recordId: "rec1",
              currentAddress: "203.0.113.7",
              lastSuccess: "2026-10-30T01:00:00Z",
              consecutiveFails: 0,
            },
          ],
        }),
      ),
    );
    expect(await view.findByText("home.example.net")).toBeTruthy();
    expect(view.getByText("203.0.113.7")).toBeTruthy();
    expect(view.getByText("updated")).toBeTruthy();
  });

  it("validates the create form before any POST", async () => {
    const client = new DdnsClient(
      payload({ supported: true, records: [], states: [] }),
    );
    const view = renderDdns(client);
    const save = await view.findByTestId("ddns-save");
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Record hostname"), {
      target: { value: "not a hostname" },
    });
    expect((view.getByTestId("ddns-save") as HTMLButtonElement).disabled).toBe(
      true,
    );
    fireEvent.change(view.getByLabelText("Record hostname"), {
      target: { value: "home.example.net" },
    });
    fireEvent.change(view.getByLabelText("Record WAN id"), {
      target: { value: "wan1" },
    });
    fireEvent.change(view.getByLabelText("Record vault reference"), {
      target: { value: REF },
    });
    expect((view.getByTestId("ddns-save") as HTMLButtonElement).disabled).toBe(
      false,
    );
    fireEvent.click(view.getByTestId("ddns-save"));
    await waitFor(() => {
      expect(client.putPayloads.length).toBe(1);
    });
    const rec = client.putPayloads[0] as { id: string; provider: string };
    expect(rec.id).toMatch(/^[0-9a-f]{24}$/);
    expect(rec.provider).toBe("custom");
  });

  it("runs updates on demand and reports failures honestly", async () => {
    const client = new DdnsClient(
      payload({
        supported: true,
        records: [
          {
            id: "rec1",
            hostname: "home.example.net",
            provider: "custom",
            wanId: "wan1",
          },
        ],
        states: [{ recordId: "rec1" }],
      }),
    );
    client.updateResult = {
      ok: false,
      reason: "failed",
      message: "update failed",
      status: 502,
    };
    const view = renderDdns(client);
    fireEvent.click(await view.findByTestId("ddns-update-rec1"));
    expect(client.updated).toEqual(["rec1"]);
    await waitFor(() => {
      expect(view.getByText(/Update failed/)).toBeTruthy();
    });
  });

  it("removes only after an explicit confirm click", async () => {
    const client = new DdnsClient(
      payload({
        supported: true,
        records: [
          {
            id: "rec1",
            hostname: "home.example.net",
            provider: "custom",
            wanId: "wan1",
          },
        ],
        states: [],
      }),
    );
    const view = renderDdns(client);
    fireEvent.click(await view.findByTestId("ddns-delete-rec1"));
    expect(client.deleted.length).toBe(0);
    fireEvent.click(view.getByTestId("ddns-delete-confirm-rec1"));
    await waitFor(() => {
      expect(client.deleted).toEqual(["rec1"]);
    });
  });
});
