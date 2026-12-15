/**
 * DuckOS V1 — locale hook.
 *
 * Reads the locale from the durable prefs store when a Provider is
 * mounted and falls back to the document attribute / detection
 * otherwise (tests, isolated pages).
 */
import { useContext } from "react";
import { detectLocale, type Locale } from "../i18n/messages";
import { PrefsContext } from "../state/store";

export function useLocale(): Locale {
  try {
    const { state } = useContext(PrefsContext) ?? {};
    if (state?.locale) return state.locale;
  } catch {
    /* outside a Provider — fall through */
  }
  return detectLocale();
}
