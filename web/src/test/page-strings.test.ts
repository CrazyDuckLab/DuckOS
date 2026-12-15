// page-strings.test.ts: CA-012 parity — every registry page must have
// a name and a question in every non-English locale, so no route can
// ever render an untranslated English heading or question.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { PAGES_BY_ID } from "../pages/registry";

type Extracted = Record<string, { n?: string; q?: string }>;

function loadBundle(locale: string): Extracted {
  const here = dirname(fileURLToPath(import.meta.url));
  const src = readFileSync(
    join(here, "..", "..", "src", "i18n", "page-strings.ts"),
    "utf8",
  );
  const match = src.match(
    new RegExp(
      `const ${locale.toUpperCase()}: Record<string, Entry> = \\{([\\s\\S]*?)\\n\\};`,
    ),
  );
  expect(match, `locale bundle ${locale} must exist`).toBeTruthy();
  const out: Extracted = {};
  // Prettier wraps entries across lines; collapse whitespace first so
  // the single-line entry regex applies regardless of formatting.
  const flat = match![1].replace(/\s+/g, " ");
  for (const m of flat.matchAll(
    /(P\d+): \{ n: "((?:[^"\\]|\\.)*)", q: "((?:[^"\\]|\\.)*)",? \}/g,
  )) {
    out[m[1]] = { n: m[2], q: m[3] };
  }
  return out;
}

describe("page-strings parity (CA-012)", () => {
  const ids = [...PAGES_BY_ID.keys()];
  it("every page id carries ru, de and es name + question", () => {
    expect(ids.length).toBeGreaterThan(90);
    for (const locale of ["RU", "DE", "ES"]) {
      const bundle = loadBundle(locale);
      const missing: string[] = [];
      for (const id of ids) {
        const e = bundle[id];
        if (!e || !e.n || !e.q) missing.push(id);
      }
      expect(missing, `${locale} missing pages: ${missing.join(",")}`).toEqual(
        [],
      );
    }
  });

  it("localizations differ from the English source (no copy-through)", () => {
    const ru = loadBundle("RU");
    for (const id of ["P001", "P007", "P042", "P094"]) {
      expect(ru[id]?.n).not.toBe(PAGES_BY_ID.get(id)!.name);
      expect(ru[id]?.q).not.toBe(PAGES_BY_ID.get(id)!.question);
    }
  });
});
