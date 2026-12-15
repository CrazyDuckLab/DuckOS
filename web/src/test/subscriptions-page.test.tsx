/**
 * DuckOS V1 — Xray Subscriptions page (P051) over the live catalog.
 *
 * Pins the real subscription management contract:
 *   - the list renders the agent catalog readback (GET
 *     /api/v1/xray/subscriptions), not the legacy config projection;
 *   - create generates the canonical 32-hex id, validates the
 *     lowercase slug name and 32-hex profile references, and refuses
 *     to POST an invalid form;
 *   - removal requires an explicit confirm click;
 *   - refusals surface the catalog's reason verbatim.
 */
import { describe, expect, it } from "vitest";
import { fireEvent, render, waitFor } from "@testing-library/react";
import { APIClient, type FetchResult } from "../api/client";
import { SubscriptionsPage } from "../configurators/services";
import { messages } from "../i18n/messages";
import type { Messages } from "../i18n/messages";
import type { PageMeta } from "../pages/registry";

const PAGE: PageMeta = {
  id: "P051",
  name: "Subscriptions",
  route: "/services/subscriptions",
  section: "services",
  icon: "subscription",
  question: "Which subscription catalogs group the xray profiles?",
  implemented: true,
  features: "catalog list; create; remove",
  packages: "agent xray",
  columns: "Subscription; profiles; state; expiry",
  filters: "subscription",
  risk: "C",
  dependencies: "agent.xray",
  runtime: "catalog readback from the privileged agent",
  diagnostics: "Doctor",
  easyHint: "Group xray profiles into subscriptions.",
};

const HEX = "aabbccddeeff00112233445566778899";

function catalog(subs: unknown[]): FetchResult<unknown[]> {
  return { ok: true, age: 0, data: subs };
}

class SubsClient extends APIClient {
  createPayloads: unknown[] = [];
  deleted: string[] = [];
  createResult: FetchResult<unknown> = {
    ok: true,
    age: 0,
    data: { ok: true },
  };
  constructor(private subs: FetchResult<unknown[]>) {
    super({ token: "t", locale: "en", onFetch: () => {} } as never);
  }
  fetchXraySubscriptions(): Promise<FetchResult<unknown[]>> {
    return Promise.resolve(this.subs);
  }
  createXraySubscription(sub: Record<string, unknown>) {
    this.createPayloads.push(sub);
    return Promise.resolve(this.createResult);
  }
  deleteXraySubscription(id: string): Promise<FetchResult<unknown>> {
    this.deleted.push(id);
    return Promise.resolve({ ok: true, age: 0, data: { ok: true } });
  }
}

function renderSubs(client: APIClient) {
  return render(
    <SubscriptionsPage
      page={PAGE}
      bundle={messages.en as Messages}
      client={client}
    />,
  );
}

describe("Subscriptions page (P051)", () => {
  it("renders the catalog readback with profiles and state", async () => {
    const view = renderSubs(
      new SubsClient(
        catalog([
          {
            id: "0123456789abcdef0123456789abcdef",
            name: "family-plan",
            profileIds: [HEX],
            enabled: true,
            expiresAt: "2026-12-01T00:00:00Z",
          },
        ]),
      ),
    );
    expect(await view.findByText("family-plan")).toBeTruthy();
    expect(view.getByText(HEX)).toBeTruthy();
    expect(view.getByText("enabled")).toBeTruthy();
  });

  it("generates the canonical id and refuses invalid forms", async () => {
    const client = new SubsClient(catalog([]));
    const view = renderSubs(client);
    const button = await view.findByTestId("sub-create");
    // Empty form stays disabled.
    expect((button as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(view.getByLabelText("Subscription name"), {
      target: { value: "Family Plan" },
    });
    expect((view.getByTestId("sub-create") as HTMLButtonElement).disabled).toBe(
      true,
    );
    fireEvent.change(view.getByLabelText("Subscription name"), {
      target: { value: "family-plan" },
    });
    fireEvent.change(view.getByLabelText("Subscription profile ids"), {
      target: { value: HEX },
    });
    expect((view.getByTestId("sub-create") as HTMLButtonElement).disabled).toBe(
      false,
    );
    fireEvent.click(view.getByTestId("sub-create"));
    await waitFor(() => {
      expect(client.createPayloads.length).toBe(1);
    });
    const payload = client.createPayloads[0] as { id: string; name: string };
    expect(payload.id).toMatch(/^[0-9a-f]{32}$/);
    expect(payload.name).toBe("family-plan");
  });

  it("removes only after an explicit confirm click", async () => {
    const client = new SubsClient(
      catalog([
        {
          id: "0123456789abcdef0123456789abcdef",
          name: "s",
          profileIds: [HEX],
        },
      ]),
    );
    const view = renderSubs(client);
    fireEvent.click(
      await view.findByTestId("sub-delete-0123456789abcdef0123456789abcdef"),
    );
    expect(client.deleted.length).toBe(0);
    fireEvent.click(
      view.getByTestId("sub-delete-confirm-0123456789abcdef0123456789abcdef"),
    );
    await waitFor(() => {
      expect(client.deleted).toEqual(["0123456789abcdef0123456789abcdef"]);
    });
  });

  it("surfaces catalog refusals verbatim", async () => {
    const client = new SubsClient(catalog([]));
    client.createResult = {
      ok: false,
      reason: "failed",
      message: "xray subscription profile is duplicated",
      status: 422,
    };
    const view = renderSubs(client);
    fireEvent.change(await view.findByLabelText("Subscription name"), {
      target: { value: "family-plan" },
    });
    fireEvent.change(view.getByLabelText("Subscription profile ids"), {
      target: { value: `${HEX}, ${HEX}` },
    });
    // Duplicated profile fails the local 32-hex-per-entry check only
    // when duplicated; both entries are valid hex, so the form passes
    // and the catalog refuses — the reason must reach the operator.
    fireEvent.click(view.getByTestId("sub-create"));
    await waitFor(() => {
      expect(
        view.getByText(
          "Subscription refused: xray subscription profile is duplicated",
        ),
      ).toBeTruthy();
    });
  });
});
