// Synthetic API responses qualify UI contracts and consent behavior, not packet flow.
import { expect, it, vi } from "vitest";
import { render, waitFor, fireEvent } from "@testing-library/react";
import { APIClient } from "../api/client";
import { PagesRouter } from "../pages/Router";
import { messages, type Locale } from "../i18n/messages";
import { v4t } from "../i18n/v4-strings";
import type {
  NetworkCurrent,
  NetworkTransactionStatus,
} from "../api/routerProxy";
import { PrefsContext, initialPrefs } from "../state/store";

const base: NetworkCurrent = {
  revision: "revision-one",
  reconciled: true,
  startup: "ready",
  configuration: {
    version: 1,
    interfaces: [
      { id: "lan", name: "br-lan", role: "lan", addresses: ["192.0.2.1/24"] },
    ],
    dns: { leakProtection: { mode: "redirect" } },
    wan: { preserve: "fixture" },
    xrayRouting: {
      version: 1,
      ipv6Mode: "explicit-only",
      outbounds: [
        { id: "proxy", protocol: "socks", address: "10.10.0.1", port: 1080 },
      ],
      clients: [
        {
          id: "client",
          interfaceId: "lan",
          sources: ["192.0.2.2/32"],
          defaultOutbound: "proxy",
          dnsResolver: "198.18.0.53",
          dnsOutbound: "proxy",
          onFailure: "fail-closed",
        },
      ],
    },
  },
  router: {
    available: true,
    configured: true,
    runtimeActive: true,
    clientCount: 1,
    generalUdpAvailable: false,
    automaticFallbackAvailable: false,
  },
};
function setup(
  locale: Locale = "en",
  available = true,
  receipt = true,
  startPending = false,
) {
  const client = new APIClient({ token: "synthetic-ui-fixture", locale });
  let pending = startPending;
  const tx = {
    id: "a".repeat(32),
    phase: "pending",
    deadline: "2026-10-27T12:00:00Z",
    remainingMs: 90000,
    supportedActions: ["confirm", "rollback"],
  };
  const calls = vi
    .spyOn(client, "fetch")
    .mockImplementation(async (path, _schema, opts) => {
      const ok = (data: unknown) => ({ ok: true as const, age: 0, data });
      if (path.endsWith("/current"))
        return ok({ ...base, router: { ...base.router, available } });
      if (path.endsWith("/status"))
        return ok({
          current: { id: base.revision },
          ...(pending ? { pending: tx } : {}),
        } satisfies NetworkTransactionStatus);
      if (path.endsWith("/diff"))
        return ok({
          baseRevision: base.revision,
          diffDigest: "fixture-digest",
          findings: [{ code: "xray_routing_changed", severity: "warning" }],
        });
      if (path.endsWith("/apply")) {
        pending = true;
        return ok({ transactionId: tx.id, phase: "pending" });
      }
      if (path.includes("/confirm/")) {
        pending = false;
        return ok({
          transactionId: tx.id,
          phase: "confirmed",
          ...(receipt
            ? { receipt: { outcome: "committed", newRevision: "two" } }
            : {}),
        });
      }
      if (path.includes("/rollback/")) {
        pending = false;
        return ok({
          transactionId: tx.id,
          phase: "rolled-back",
          receipt: { outcome: "rolled-back", newRevision: "one" },
        });
      }
      throw new Error(`Unexpected request: ${path} ${opts?.method}`);
    });
  const view = render(
    <PrefsContext.Provider
      value={{ state: { ...initialPrefs, locale }, dispatch: () => {} }}
    >
      <PagesRouter
        route="/routing/policies"
        navigate={() => {}}
        bundle={messages[locale]}
        client={client}
        token="synthetic-ui-fixture"
      />
    </PrefsContext.Provider>,
  );
  return {
    view,
    calls,
    tr: (key: Parameters<typeof v4t>[1]) => v4t(locale, key),
  };
}
for (const locale of ["en", "ru", "de", "es"] as const) {
  it(`P028 reads the canonical API and requires explicit Apply/Confirm in ${locale}`, async () => {
    const { view, calls, tr } = setup(locale);
    const review = await view.findByRole("button", {
      name: tr("routerProxy.review"),
    });
    await waitFor(() => expect(review).toBeEnabled());
    expect(view.getByText(tr("routerProxy.runtimeActive"))).toBeVisible();
    fireEvent.click(review);
    const apply = await view.findByRole("button", {
      name: tr("routerProxy.apply"),
    });
    expect(calls.mock.calls.some(([path]) => path.endsWith("/apply"))).toBe(
      false,
    );
    const diff = calls.mock.calls.find(([path]) => path.endsWith("/diff"));
    expect(diff?.[2]?.body).toEqual({
      expected: "revision-one",
      candidate: base.configuration,
    });
    fireEvent.click(apply);
    const confirm = await view.findByRole("button", {
      name: tr("routerProxy.confirm"),
    });
    const request = calls.mock.calls.find(([path]) => path.endsWith("/apply"));
    expect(request?.[2]?.body).toEqual({
      requestId: expect.stringMatching(/^[a-f0-9]{32}$/),
      expected: "revision-one",
      candidate: base.configuration,
      reason: "router.proxy.configure",
      windowSeconds: 120,
    });
    expect(calls.mock.calls.some(([path]) => path.includes("/confirm/"))).toBe(
      false,
    );
    expect(view.queryByText(tr("routerProxy.saved"))).not.toBeInTheDocument();
    fireEvent.click(confirm);
    await view.findByText(tr("routerProxy.saved"));
    expect(
      calls.mock.calls.some(([path]) => path.startsWith("/api/v1/objects")),
    ).toBe(false);
  });
  it(`Unavailable runtime disables editing in ${locale}`, async () => {
    const { view, tr } = setup(locale, false);
    await view.findByText(tr("routerProxy.unavailable"));
    expect(
      view.getByRole("button", { name: tr("routerProxy.review") }),
    ).toBeDisabled();
    expect(
      view.getByRole("button", { name: tr("routerProxy.addOutbound") }),
    ).toBeDisabled();
  });
}
it("does not invent success without a durable commit receipt", async () => {
  const { view, tr } = setup("en", true, false, true);
  fireEvent.click(
    await view.findByRole("button", { name: tr("routerProxy.confirm") }),
  );
  expect(await view.findByRole("alert")).toHaveTextContent(
    tr("routerProxy.receiptMissing"),
  );
  expect(view.queryByText(tr("routerProxy.saved"))).not.toBeInTheDocument();
});
it("an existing pending transaction may be rolled back without auto-confirm", async () => {
  const { view, calls, tr } = setup("en", true, true, true);
  fireEvent.click(
    await view.findByRole("button", { name: tr("routerProxy.rollback") }),
  );
  await waitFor(() =>
    expect(calls.mock.calls.some(([path]) => path.includes("/rollback/"))).toBe(
      true,
    ),
  );
  expect(calls.mock.calls.some(([path]) => path.includes("/confirm/"))).toBe(
    false,
  );
  expect(view.queryByText(tr("routerProxy.saved"))).not.toBeInTheDocument();
});

it("requires DNS protection consent and preserves the remaining DNS configuration", async () => {
  const { view, calls, tr } = setup();
  const review = await view.findByRole("button", {
    name: tr("routerProxy.review"),
  });
  await waitFor(() => expect(review).toBeEnabled());
  const consent = view.getByRole("checkbox", {
    name: tr("routerProxy.protectDNS"),
  });
  expect(consent).toBeChecked();
  fireEvent.click(consent);
  fireEvent.click(review);
  await view.findByText(tr("routerProxy.dnsRequired"));
  expect(calls.mock.calls.some(([path]) => path.endsWith("/diff"))).toBe(false);
  fireEvent.click(consent);
  fireEvent.click(review);
  await view.findByRole("button", { name: tr("routerProxy.apply") });
  expect(
    calls.mock.calls.find(([path]) => path.endsWith("/diff"))?.[2]?.body,
  ).toEqual({ expected: base.revision, candidate: base.configuration });
});
