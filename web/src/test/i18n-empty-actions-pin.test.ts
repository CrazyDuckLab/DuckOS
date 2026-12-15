// i18n-empty-actions-pin.test.ts: the raw-key regression witnessed on
// the installed backend (dialog__routing_bgp.png, build 9f2d229): the
// ObjectsPage empty state rendered the literal string
// "empty.routes.action" because the key did not exist in any locale
// and v4t falls back to the path. Pins: every empty-state key derived
// by emptyKeyForKind must have .title/.body/.action in ALL locales.
import { expect, it } from "vitest";
import { v4Messages, v4t } from "../i18n/v4-strings";
import type { Locale } from "../i18n/messages";

const emptyKeys = [
  "empty.routes",
  "empty.dhcpLeases",
  "empty.wireguardPeers",
  "empty.xray",
  "empty.dns",
  "empty.generic",
];
const locales: Locale[] = ["en", "ru", "de", "es"];

it("every empty-state key has title/body/action in all locales (no raw keys render)", () => {
  for (const k of emptyKeys) {
    for (const suffix of ["title", "body", "action"]) {
      for (const l of locales) {
        const rendered = v4t(l, `${k}.${suffix}`);
        expect(
          rendered,
          `${k}.${suffix} missing for locale ${l} (v4t renders the raw key)`,
        ).not.toMatch(/^empty\./);
        expect(rendered, `${k}.${suffix} for ${l} is empty`).not.toBe("");
        expect(
          (v4Messages[l] as Record<string, unknown>)[`${k}.${suffix}`],
        ).toBeTruthy();
      }
    }
  }
});
