/**
 * Shared SVG geometry, scale, and color-resolution helpers for AffectUI-ported charts.
 *
 * Color discipline (`visualization-map-v2.md` §1 & `tokens.css` §viz):
 * - Magnitude uses neutral CompozyOS `viz-*` ink (never AffectUI's rainbow palette).
 * - Previous-period series uses dashed `--color-viz-other`.
 * - Signal tone (`success`, `warning`, `danger`, `info`) appears ONLY when the series explicitly
 *   declares a semantic state (e.g. over-budget cap, failed runs).
 */
import type { ChartSeries, TranscriptTone } from "../types";
import { isFiniteNumber, niceMax, niceRange, toneColorVar } from "./format";

export interface ChartGeometry {
  ys: (number | null)[][];
  zero: number;
  min: number;
  max: number;
  empty: boolean;
}

export interface SeriesPathShapes {
  line: string;
  area: string;
  lone: [number, number][];
}

/** Resolves stroke/bar color for a chart series using `tokens.css` §viz ink first. */
export function resolveSeriesColor(
  series: ChartSeries,
  nonPreviousIndex: number,
  variant: "line" | "area" | "bar" | "sparkline"
): string {
  const signal = toneColorVar(series.tone);
  if (signal) return signal;
  if (series.previous) return "var(--color-viz-other)";
  if (nonPreviousIndex === 0) {
    return variant === "bar"
      ? "color-mix(in srgb, var(--color-fg) 68%, transparent)"
      : "color-mix(in srgb, var(--color-fg) 84%, transparent)";
  }
  if (nonPreviousIndex === 1) return "var(--color-viz-line)";
  return "var(--color-viz-other)";
}

/** Resolves ink alpha steps for stacked bar segments (`visualization-map-v2.md` §1). */
export function resolveStackedColor(series: ChartSeries, index: number): string {
  const signal = toneColorVar(series.tone);
  if (signal) return signal;
  const alphas = [82, 50, 30, 18, 11];
  const pct = alphas[index % alphas.length] ?? 18;
  return `color-mix(in srgb, var(--color-fg) ${pct}%, transparent)`;
}

/** Computes 0–100 viewBox Y coordinates and axis bounds, faithfully ported from `trend-chart-clean.tsx`. */
export function computeTrendGeometry(options: {
  values: readonly (readonly (number | null)[])[];
  variant: "line" | "area" | "bar" | "sparkline";
  zero: boolean;
  limitValue?: number;
}): ChartGeometry {
  const { values, variant, zero, limitValue } = options;
  const spark = variant === "sparkline";
  const bars = variant === "bar";

  const flat = values.flat().filter(isFiniteNumber);
  const empty = flat.length === 0 || (!spark && flat.every(v => v === 0));

  const withLimit = isFiniteNumber(limitValue) ? [...flat, limitValue * 1.1] : flat;
  const top = Math.max(0, ...withLimit);
  const low = Math.min(0, ...flat);
  const both = top > 0 && low < 0 ? Math.max(niceMax(top), niceMax(-low)) : 0;
  const sLo = flat.length > 0 ? Math.min(...flat) : 0;
  const sHi = flat.length > 0 ? Math.max(...flat) : 1;

  const zoom = !zero && !bars && !spark && flat.length > 0 ? niceRange(sLo, sHi) : null;
  const max = zoom ? zoom[1] : both || (top > 0 || low === 0 ? niceMax(top) : 0);
  const min = zoom ? zoom[0] : both ? -both : low < 0 ? -niceMax(-low) : 0;
  const span = max - min || 1;

  const yOf = (v: number) =>
    spark
      ? sHi === sLo
        ? 50
        : 10 + ((sHi - v) / (sHi - sLo)) * 80
      : ((max - v) / span) * 100;

  const zeroY = spark ? 100 : Math.min(100, Math.max(0, yOf(0)));
  const ys = values.map(row => row.map(v => (v === null ? null : yOf(v))));

  return { ys, zero: zeroY, min, max, empty };
}

/** Builds SVG polyline, area, and isolated-point coordinates with gaps on `null`. */
export function buildSeriesShapes(
  ys: readonly (number | null)[],
  xOf: (index: number) => number,
  zeroY: number
): SeriesPathShapes {
  const runs: [number, number][][] = [];
  ys.forEach((v, i) => {
    if (v === null) return;
    if (i === 0 || ys[i - 1] === null || runs.length === 0) {
      runs.push([]);
    }
    runs[runs.length - 1]!.push([xOf(i), v]);
  });

  const line = runs
    .map(run =>
      run.map(([px, py], j) => `${j ? "L" : "M"}${px.toFixed(2)},${py.toFixed(2)}`).join("")
    )
    .join("");

  const area = runs
    .filter(run => run.length > 1)
    .map(run => {
      const startX = run[0]![0].toFixed(2);
      const endX = run[run.length - 1]![0].toFixed(2);
      const body = run
        .map(([px, py], j) => `${j ? "L" : "M"}${px.toFixed(2)},${py.toFixed(2)}`)
        .join("");
      return `${body}L${endX},${zeroY.toFixed(2)}L${startX},${zeroY.toFixed(2)}Z`;
    })
    .join("");

  const lone = runs.filter(run => run.length === 1).map(run => run[0]!);
  return { line, area, lone };
}

/** SVG circular arc segment for ring variants (`project-card-clean.tsx` `arc()`). */
export function ringArcPath(from: number, to: number, radius: number, center: number): string {
  const point = (t: number) => {
    const angle = t * Math.PI * 2 - Math.PI / 2;
    return `${(center + radius * Math.cos(angle)).toFixed(2)} ${(center + radius * Math.sin(angle)).toFixed(2)}`;
  };
  return `M ${point(from)} A ${radius} ${radius} 0 ${to - from > 0.5 ? 1 : 0} 1 ${point(to)}`;
}

/** Computes clamped horizontal popover nudge so tooltips stay inside the chart root. */
export function computeTooltipNudge(options: {
  rootRect: DOMRect;
  plotRect: DOMRect;
  tipWidth: number;
  xPercent: number;
  flip: boolean;
  gap: number;
  margin: number;
}): number {
  const { rootRect, plotRect, tipWidth, xPercent, flip, gap, margin } = options;
  const anchor = plotRect.left + (xPercent / 100) * plotRect.width;
  const left = flip ? anchor - gap - tipWidth : anchor + gap;
  const lo = rootRect.left + margin;
  const hi = rootRect.right - margin - tipWidth;
  if (left < lo) return Math.round(lo - left);
  if (left > hi) return Math.round(Math.max(lo, hi) - left);
  return 0;
}

/** Semantic signal tone color for an over-limit cap line / bar highlight. */
export function limitToneColor(tone?: TranscriptTone): string {
  return toneColorVar(tone) ?? "var(--color-warning)";
}
