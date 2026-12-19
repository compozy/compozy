import * as m from "@compozy/i18n/messages/ui_content";
import { getLocale } from "@compozy/i18n";
/**
 * SVG geometry, scale, and ink resolution for the plain-SVG chart engine, ported from AffectUI
 * `trend-chart-clean.tsx`, `breakdown-chart-clean.tsx`, and `project-card-clean.tsx`.
 *
 * Ink discipline (`tokens.css` §viz): magnitude uses neutral ink, the previous period uses
 * dashed `--color-viz-other`, and a signal tone appears only when a series declares one.
 */
import { isFiniteNumber, niceMax, niceRange, toneColorVar } from "./chart-format";
import type { ChartSeries, PlotSeries } from "./chart-types";

export type TrendVariant = "line" | "area" | "bar" | "sparkline";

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

/** Turns each series' `previous` values into their own dashed row, after the current row. */
export function expandPlotSeries(
  series: readonly ChartSeries[],
  locale = getLocale()
): PlotSeries[] {
  const rows: PlotSeries[] = [];
  for (const [index, entry] of series.entries()) {
    rows.push({
      key: `s${index}`,
      label: entry.label,
      values: entry.values,
      previous: false,
      tone: entry.tone,
      color: entry.color,
    });
    if (entry.previous) {
      rows.push({
        key: `s${index}-previous`,
        label:
          series.length === 1
            ? m.ui_content_previous_period({}, { locale })
            : m.ui_content_previous_series({ label: entry.label }, { locale }),
        values: entry.previous,
        previous: true,
      });
    }
  }
  return rows;
}

/** Stroke or bar ink for one plot row. `rank` counts current (non-previous) rows only. */
export function resolveSeriesColor(
  series: PlotSeries,
  rank: number,
  variant: TrendVariant
): string {
  if (series.color) return series.color;
  const signal = toneColorVar(series.tone);
  if (signal) return signal;
  if (series.previous) return "var(--color-viz-other)";
  if (rank === 0) {
    return variant === "bar"
      ? "color-mix(in srgb, var(--color-fg) 68%, transparent)"
      : "color-mix(in srgb, var(--color-fg) 84%, transparent)";
  }
  if (rank === 1) return "var(--color-viz-line)";
  return "var(--color-viz-other)";
}

const STACK_ALPHAS = [82, 50, 30, 18, 11] as const;

/** Ink alpha steps for stacked segments. */
export function resolveStackedColor(series: ChartSeries, index: number): string {
  if (series.color) return series.color;
  const signal = toneColorVar(series.tone);
  if (signal) return signal;
  const pct = STACK_ALPHAS[index % STACK_ALPHAS.length] ?? 18;
  return `color-mix(in srgb, var(--color-fg) ${pct}%, transparent)`;
}

/** 0–100 viewBox Y coordinates and axis bounds. */
export function computeTrendGeometry(options: {
  values: readonly (readonly (number | null)[])[];
  variant: TrendVariant;
  zero: boolean;
  limitValue?: number;
}): ChartGeometry {
  const { values, variant, zero, limitValue } = options;
  const spark = variant === "sparkline";
  const bars = variant === "bar";

  const flat: number[] = [];
  for (const row of values) {
    for (const value of row) if (isFiniteNumber(value)) flat.push(value);
  }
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

  const yOf = (v: number) => {
    if (!spark) return ((max - v) / span) * 100;
    return sHi === sLo ? 50 : 10 + ((sHi - v) / (sHi - sLo)) * 80;
  };

  const zeroY = spark ? 100 : Math.min(100, Math.max(0, yOf(0)));
  const ys = values.map(row => row.map(v => (v === null ? null : yOf(v))));
  return { ys, zero: zeroY, min, max, empty };
}

function pathOf(run: readonly [number, number][]): string {
  let out = "";
  for (const [j, [px, py]] of run.entries()) {
    out += `${j ? "L" : "M"}${px.toFixed(2)},${py.toFixed(2)}`;
  }
  return out;
}

/** Line, area, and isolated-point coordinates. `null` splits the path into runs. */
export function buildSeriesShapes(
  ys: readonly (number | null)[],
  xs: readonly number[],
  zeroY: number
): SeriesPathShapes {
  const runs: [number, number][][] = [];
  let open = false;
  for (const [i, v] of ys.entries()) {
    if (v === null) {
      open = false;
      continue;
    }
    if (!open) runs.push([]);
    open = true;
    runs[runs.length - 1]?.push([xs[i] ?? 0, v]);
  }

  let line = "";
  let area = "";
  const lone: [number, number][] = [];
  for (const run of runs) {
    line += pathOf(run);
    const first = run[0];
    const last = run[run.length - 1];
    if (run.length === 1 && first) lone.push(first);
    if (run.length > 1 && first && last) {
      area += `${pathOf(run)}L${last[0].toFixed(2)},${zeroY.toFixed(2)}L${first[0].toFixed(2)},${zeroY.toFixed(2)}Z`;
    }
  }
  return { line, area, lone };
}

/** SVG circular arc from `from` to `to` (0–1 of a full turn). */
export function ringArcPath(from: number, to: number, radius: number, center: number): string {
  const point = (t: number) => {
    const angle = t * Math.PI * 2 - Math.PI / 2;
    return `${(center + radius * Math.cos(angle)).toFixed(2)} ${(center + radius * Math.sin(angle)).toFixed(2)}`;
  };
  return `M ${point(from)} A ${radius} ${radius} 0 ${to - from > 0.5 ? 1 : 0} 1 ${point(to)}`;
}

/** Horizontal nudge that keeps a tooltip inside the chart root. */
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
