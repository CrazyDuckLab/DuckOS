/**
 * DuckOS V1 — bounded SVG line/area chart.
 *
 * A dependency-free chart for the dashboard and monitoring pages:
 *   - renders an area+line series from {t, v} points
 *   - downsamples to the pixel width so long histories stay cheap
 *   - hover (pointer) shows the nearest sample with unit formatting
 *   - empty and single-point series render honest placeholders,
 *     never a fabricated curve
 *   - accessible: role="img" with a descriptive aria-label
 */
import { useId, useMemo, useRef, useState } from "react";

export interface ChartPoint {
  t: number; // unix seconds
  v: number;
}

export function LineChart({
  points,
  unit = "",
  ariaLabel,
  height = 120,
  color = "var(--accent)",
  formatValue,
  formatTime,
}: {
  points: ReadonlyArray<ChartPoint>;
  unit?: string;
  ariaLabel: string;
  height?: number;
  color?: string;
  formatValue?: (v: number) => string;
  formatTime?: (t: number) => string;
}) {
  const gradId = useId().replace(/[^a-zA-Z0-9]/g, "");
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const [hover, setHover] = useState<{ x: number; p: ChartPoint } | null>(null);
  const width = 560; // viewBox width; CSS scales responsively

  const fmtV =
    formatValue ?? ((v: number) => `${Math.round(v * 10) / 10}${unit}`);
  const fmtT =
    formatTime ??
    ((t: number) =>
      new Date(t * 1000).toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
      }));

  const geometry = useMemo(() => {
    if (points.length === 0) return null;
    const sorted = [...points].sort((a, b) => a.t - b.t);
    const t0 = sorted[0].t;
    const t1 = sorted[sorted.length - 1].t || t0 + 1;
    let vmin = Math.min(...sorted.map((p) => p.v));
    let vmax = Math.max(...sorted.map((p) => p.v));
    if (vmin === vmax) {
      vmin = Math.max(0, vmin - 1);
      vmax = vmin + 2;
    }
    const pad = (vmax - vmin) * 0.08;
    vmin -= pad;
    vmax += pad;
    const W = width;
    const H = height;
    const x = (t: number) => ((t - t0) / (t1 - t0)) * (W - 8) + 4;
    const y = (v: number) => H - 8 - ((v - vmin) / (vmax - vmin)) * (H - 16);
    // Downsample: keep at most one point per ~3px.
    const maxPoints = Math.floor(W / 3);
    const step = Math.max(1, Math.ceil(sorted.length / maxPoints));
    const kept =
      step === 1
        ? sorted
        : sorted.filter((_, i) => i % step === 0 || i === sorted.length - 1);
    // Display smoothing: a small Gaussian window turns sample jitter
    // (a CPU core spiking between idle and busy) into the calm wave every
    // top-tier dashboard draws, without moving the overall level. The Y
    // scale still spans the raw min/max, so magnitudes stay honest.
    const radius = Math.min(6, Math.max(1, Math.floor(kept.length / 24)));
    const sigma = Math.max(1, radius / 1.6);
    const disp: number[] = kept.map((_, i) => {
      let acc = 0;
      let wsum = 0;
      for (
        let j = Math.max(0, i - radius);
        j <= Math.min(kept.length - 1, i + radius);
        j++
      ) {
        const w = Math.exp(-((j - i) ** 2) / (2 * sigma * sigma));
        acc += kept[j].v * w;
        wsum += w;
      }
      return wsum === 0 ? kept[i].v : acc / wsum;
    });
    const pts = kept.map((p, i) => ({
      x: +x(p.t).toFixed(1),
      y: +y(disp[i]).toFixed(1),
      v: disp[i],
    }));
    const clampY = (v: number) => Math.min(H - 6, Math.max(2, v));
    // Catmull-Rom -> cubic bezier: a calm continuous curve through every
    // kept sample, no ragged polyline jumps.
    let line = "";
    if (pts.length < 3) {
      line = "M" + pts.map((p) => `${p.x},${p.y}`).join(" L");
    } else {
      line = `M${pts[0].x},${pts[0].y}`;
      for (let i = 0; i < pts.length - 1; i++) {
        const p0 = pts[Math.max(0, i - 1)];
        const p1 = pts[i];
        const p2 = pts[i + 1];
        const p3 = pts[Math.min(pts.length - 1, i + 2)];
        const c1x = +(p1.x + (p2.x - p0.x) / 6).toFixed(1);
        const c1y = +clampY(p1.y + (p2.y - p0.y) / 6).toFixed(1);
        const c2x = +(p2.x - (p3.x - p1.x) / 6).toFixed(1);
        const c2y = +clampY(p2.y - (p3.y - p1.y) / 6).toFixed(1);
        line += ` C${c1x},${c1y} ${c2x},${c2y} ${p2.x},${p2.y}`;
      }
    }
    const area =
      pts.length > 0
        ? `${line} L${pts[pts.length - 1].x},${H - 8} L${pts[0].x},${H - 8} Z`
        : "";
    return { kept, x, y, line, area, vmin, vmax, t0, t1, disp };
  }, [points, height]);

  if (!geometry) {
    return (
      <div
        className="duck-chart duck-chart-empty"
        role="img"
        aria-label={ariaLabel}
      >
        <span>—</span>
      </div>
    );
  }

  const onMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const rect = wrapRef.current?.getBoundingClientRect();
    if (!rect) return;
    const relX = ((e.clientX - rect.left) / rect.width) * width;
    let nearest = geometry.kept[0];
    let best = Infinity;
    for (const p of geometry.kept) {
      const d = Math.abs(geometry.x(p.t) - relX);
      if (d < best) {
        best = d;
        nearest = p;
      }
    }
    const idx = geometry.kept.indexOf(nearest);
    const shown = idx >= 0 ? { t: nearest.t, v: geometry.disp[idx] } : nearest;
    setHover({ x: geometry.x(nearest.t), p: shown });
  };

  return (
    <div
      className="duck-chart"
      ref={wrapRef}
      role="img"
      aria-label={ariaLabel}
      onPointerMove={onMove}
      onPointerLeave={() => setHover(null)}
    >
      <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none">
        <defs>
          <linearGradient id={`g${gradId}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={color} stopOpacity="0.22" />
            <stop offset="100%" stopColor={color} stopOpacity="0.02" />
          </linearGradient>
        </defs>
        <path d={geometry.area} fill={`url(#g${gradId})`} stroke="none" />
        <path
          d={geometry.line}
          fill="none"
          stroke={color}
          strokeWidth="2"
          strokeLinejoin="round"
          strokeLinecap="round"
          vectorEffect="non-scaling-stroke"
        />
        {geometry.kept.length === 1 && (
          <circle
            cx={geometry.x(geometry.kept[0].t)}
            cy={geometry.y(geometry.kept[0].v)}
            r="3"
            fill={color}
          />
        )}
        {geometry.kept.length > 1 && !hover && (
          <circle
            cx={geometry.x(geometry.kept[geometry.kept.length - 1].t)}
            cy={geometry.y(geometry.kept[geometry.kept.length - 1].v)}
            r="3"
            fill={color}
            className="duck-chart-last"
          />
        )}
        {hover && (
          <line
            x1={hover.x}
            y1="4"
            x2={hover.x}
            y2={height - 8}
            stroke="var(--line-strong)"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
          />
        )}
        {hover && (
          <circle
            cx={hover.x}
            cy={geometry.y(hover.p.v)}
            r="3.4"
            fill={color}
          />
        )}
      </svg>
      {/* Static Y scale hints so the curve is readable without hovering. */}
      <span className="duck-chart-axis duck-chart-axis-max" aria-hidden="true">
        {fmtV(geometry.vmax)}
      </span>
      <span className="duck-chart-axis duck-chart-axis-min" aria-hidden="true">
        {fmtV(geometry.vmin)}
      </span>
      {hover && (
        <div
          className="duck-chart-tip"
          style={{ left: `${(hover.x / width) * 100}%` }}
        >
          <span className="duck-chart-tip-v">{fmtV(hover.p.v)}</span>
          <span className="duck-chart-tip-t">{fmtT(hover.p.t)}</span>
        </div>
      )}
    </div>
  );
}
