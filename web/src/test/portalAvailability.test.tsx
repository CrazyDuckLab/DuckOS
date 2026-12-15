// These fixtures prove disabled UI behavior, not installed guest networking.
import { expect, it, vi } from "vitest";
import { render } from "@testing-library/react";
import { APIClient } from "../api/client";
import { PortalPage } from "../pages/Portal";
import { PAGES_BY_ID } from "../pages/registry";
import { PrefsContext, initialPrefs } from "../state/store";
import { v4t } from "../i18n/v4-strings";
for (const locale of ["en", "ru", "de", "es"] as const) {
  it(`does not offer immediate portal/room activation in ${locale}`, async () => {
    const client = new APIClient({ token: "synthetic-fixture", locale });
    vi.spyOn(client, "fetchPortal").mockResolvedValue({
      ok: true,
      age: 0,
      data: {
        configurationAvailable: false,
        recoveryRequired: false,
        config: {
          schemaVersion: "1",
          enabled: false,
          interfaceId: "guest",
          interfaceName: "brguest",
          portalPort: 8080,
          sessionTtl: "4h",
          maxSessions: 16,
        },
        sessions: [],
        authorizedIps: [],
        pageListening: false,
      },
    });
    vi.spyOn(client, "fetchHotelRooms").mockResolvedValue({
      ok: true,
      age: 0,
      data: { model: { rooms: [] } },
    });
    const mutate = vi.spyOn(client, "upsertHotelRoom");
    const view = render(
      <PrefsContext.Provider
        value={{ state: { ...initialPrefs, locale }, dispatch: () => {} }}
      >
        <PortalPage page={PAGES_BY_ID.get("P066")!} client={client} />
      </PrefsContext.Provider>,
    );
    await view.findByText(v4t(locale, "portal.safeApplyUnavailable"));
    expect(
      view.getByRole("button", { name: v4t(locale, "portal.addRoom") }),
    ).toBeDisabled();
    expect(
      view.getByRole("button", { name: v4t(locale, "portal.authorize") }),
    ).toBeDisabled();
    expect(mutate).not.toHaveBeenCalled();
  });
}
