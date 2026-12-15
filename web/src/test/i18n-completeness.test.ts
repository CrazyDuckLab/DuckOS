/**
 * Localization completeness: every v4 key must exist in every locale,
 * and the four main Messages bundles must stay key-complete so a new
 * UI string can never ship English-only.
 */
import { describe, expect, it } from "vitest";
import { messages, type Locale } from "../i18n/messages";
import { v4Messages } from "../i18n/v4-strings";

const LOCALES: Locale[] = ["en", "ru", "de", "es"];

function keysOf(obj: Record<string, unknown>, prefix = ""): string[] {
  return Object.entries(obj).flatMap(([k, v]) =>
    v && typeof v === "object"
      ? keysOf(v as Record<string, unknown>, `${prefix}${k}.`)
      : [`${prefix}${k}`],
  );
}

describe("i18n completeness", () => {
  it("v4 bundles share one key set across locales", () => {
    const base = new Set(keysOf(v4Messages.en as Record<string, unknown>));
    expect(base.size).toBeGreaterThan(100);
    for (const loc of LOCALES) {
      const keys = new Set(keysOf(v4Messages[loc] as Record<string, unknown>));
      const missing = [...base].filter((k) => !keys.has(k));
      const extra = [...keys].filter((k) => !base.has(k));
      expect(missing, `${loc} missing v4 keys`).toEqual([]);
      expect(extra, `${loc} has unknown v4 keys`).toEqual([]);
    }
  });

  it("main Messages bundles share one key set across locales", () => {
    const base = new Set(
      keysOf(messages.en as unknown as Record<string, unknown>),
    );
    for (const loc of LOCALES) {
      const keys = new Set(
        keysOf(messages[loc] as unknown as Record<string, unknown>),
      );
      const missing = [...base].filter((k) => !keys.has(k));
      expect(missing, `${loc} missing message keys`).toEqual([]);
    }
  });

  it("Russian is a real translation, not copied English", () => {
    const ru = v4Messages.ru as Record<string, unknown>;
    const en = v4Messages.en as Record<string, unknown>;
    const sample = ["topbar.themeLight", "nav.safemode", "portal.status"];
    for (const k of sample) {
      expect(String(ru[k])).not.toBe(String(en[k]));
      expect(String(ru[k])).toMatch(/[А-Яа-яЁё]/);
    }
  });
});
