/** The navigation mark and the browser tab share exactly the same geometry. */
import { BrandMark } from "../icons";
import { renderToStaticMarkup } from "react-dom/server";
import { createElement } from "react";
import { describe, expect, it } from "vitest";
import { readFileSync, existsSync } from "node:fs";
import { resolve } from "node:path";

describe("Favicon / brand asset", () => {
  const webRoot = resolve(__dirname, "..", "..");

  it("index.html links to /favicon.svg", () => {
    const html = readFileSync(resolve(webRoot, "index.html"), "utf8");
    expect(html).toMatch(/<link[^>]+rel="icon"[^>]+href="\/favicon\.svg"/);
  });

  it("matches the header in light and dark browser tabs", () => {
    const svg = readFileSync(resolve(webRoot, "public", "favicon.svg"), "utf8");
    const paths = (markup: string) =>
      Array.from(
        new DOMParser()
          .parseFromString(markup, "image/svg+xml")
          .querySelectorAll("path"),
        (p) => p.getAttribute("d"),
      );
    expect(paths(svg)).toHaveLength(2);
    expect(paths(svg)).toEqual(
      paths(renderToStaticMarkup(createElement(BrandMark))),
    );
    expect(svg).toContain("prefers-color-scheme: dark");
    expect(svg).not.toContain("<rect");
  });

  it("no obsolete standalone mascot assets remain", () => {
    expect(existsSync(resolve(webRoot, "public", "duck.svg"))).toBe(false);
    expect(existsSync(resolve(webRoot, "src", "brand", "DuckMark.tsx"))).toBe(
      false,
    );
  });
});
