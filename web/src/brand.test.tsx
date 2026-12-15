import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BrandMark } from "./icons";

describe("BrandMark", () => {
  it("renders the approved outline and eye as decorative paths", () => {
    const { container } = render(<BrandMark />);
    const svg = container.querySelector("svg");
    expect(svg).not.toBeNull();
    expect(svg?.querySelectorAll("path")).toHaveLength(2);
    expect(svg?.querySelector("rect")).toBeNull();
    expect(svg?.querySelector("path")?.getAttribute("stroke")).toBe(
      "currentColor",
    );
    expect(svg?.getAttribute("aria-hidden")).toBe("true");
    expect(svg?.querySelectorAll("image, img").length).toBe(0);
  });

  it("honours the size prop", () => {
    const { container } = render(<BrandMark size={48} />);
    const svg = container.querySelector("svg");
    expect(svg?.getAttribute("width")).toBe("48");
    expect(svg?.getAttribute("height")).toBe("48");
  });
});
