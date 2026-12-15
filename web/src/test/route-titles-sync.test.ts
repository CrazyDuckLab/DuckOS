// route-titles-sync.test.ts: CA-010 — the e2e route-smoke's
// route→title fixture must stay in lockstep with the page registry:
// every registry route is present with the registry's page id and
// English name, and no stale entries remain.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { PAGES_BY_ID } from "../pages/registry";

describe("route-titles fixture sync (CA-010)", () => {
  it("matches the registry exactly", () => {
    const here = dirname(fileURLToPath(import.meta.url));
    const raw = readFileSync(
      join(here, "..", "..", "..", "e2e", "fixtures", "route-titles.json"),
      "utf8",
    );
    const map = JSON.parse(raw) as Record<
      string,
      { id: string; title: string }
    >;

    const registryRoutes = new Map<string, { id: string; title: string }>();
    for (const page of PAGES_BY_ID.values()) {
      registryRoutes.set(page.route, { id: page.id, title: page.name });
    }
    expect(Object.keys(map).sort()).toEqual([...registryRoutes.keys()].sort());
    for (const [route, entry] of Object.entries(map)) {
      expect(entry, `route ${route}`).toEqual(registryRoutes.get(route));
    }
  });
});
