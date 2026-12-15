import { describe, expect, it } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { LineChart } from "./LineChart";

const pts = Array.from({ length: 20 }, (_, i) => ({
  t: 1700000000 + i * 30,
  v: i * 5,
}));

describe("LineChart", () => {
  it("renders an accessible chart with data", () => {
    render(<LineChart points={pts} unit="%" ariaLabel="CPU" />);
    expect(screen.getByRole("img", { name: "CPU" })).toBeTruthy();
  });
  it("renders an honest empty state without fabricating a curve", () => {
    render(<LineChart points={[]} ariaLabel="CPU" />);
    const el = screen.getByRole("img", { name: "CPU" });
    expect(el.className).toContain("duck-chart-empty");
  });
  it("renders a single point as a dot", () => {
    const { container } = render(
      <LineChart points={[{ t: 1, v: 2 }]} ariaLabel="one" />,
    );
    expect(container.querySelector("svg circle")).toBeTruthy();
  });
  it("shows a tooltip with the nearest sample on hover", () => {
    const { container } = render(
      <LineChart points={pts} unit="%" ariaLabel="CPU" />,
    );
    const wrap = container.querySelector(".duck-chart")!;
    fireEvent.pointerMove(wrap, { clientX: 10, clientY: 10 });
    expect(container.querySelector(".duck-chart-tip")).toBeTruthy();
  });
  it("keeps unsorted input deterministic (sorts by time)", () => {
    const { container } = render(
      <LineChart points={[...pts].reverse()} ariaLabel="rev" />,
    );
    const d = container.querySelector("svg path")!.getAttribute("d")!;
    // The smooth path is a sequence of M/C segments; every coordinate pair
    // ends in ",y". Anchor points start with M; curve targets are the last
    // pair of each C triple — both must advance monotonically in x.
    const anchors = [
      ...d.matchAll(/M([\d.]+),[\d.]+(?=[^)]*$)/g),
      ...d.matchAll(/C[\d.]+,[\d.]+ [\d.]+,[\d.]+ ([\d.]+),[\d.]+/g),
    ].map((m) => parseFloat(m[1]));
    expect(anchors.length).toBeGreaterThan(1);
    for (let i = 1; i < anchors.length; i++)
      expect(anchors[i]).toBeGreaterThanOrEqual(anchors[i - 1]);
  });
  it("smooths the series with a curved path, not a ragged polyline", () => {
    const { container } = render(<LineChart points={pts} ariaLabel="smooth" />);
    const svg = container.querySelector("svg")!;
    expect(svg.querySelector("polyline")).toBeNull();
    const d = svg.querySelector("path")!.getAttribute("d")!;
    expect(d).toMatch(/C[\d.]+,[\d.]+ [\d.]+,[\d.]+ [\d.]+,[\d.]+/);
  });
});
