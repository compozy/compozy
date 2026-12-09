/**
 * Pure layout model for `TrendChart`: values, ink, geometry, path shapes, the limit line,
 * direct end labels, and tooltip rows. Kept out of the component so rendering stays declarative.
 */
import { isFiniteNumber } from "./chart-format";
import {
  buildSeriesShapes,
  computeTrendGeometry,
  resolveSeriesColor,
  type ChartGeometry,
  type SeriesPathShapes,
  type TrendVariant,
} from "./chart-geometry";
import type { ChartLimit, PlotSeries } from "./chart-types";

export interface DirectSeriesLabel {
  key: string;
  label: string;
  y: number;
  previous: boolean;
}

export interface TooltipSeriesRow {
  key: string;
  index: number;
  label: string;
  previous: boolean;
  color: string;
  value: number | null;
}

export interface TrendChartModel {
  count: number;
  spark: boolean;
  bars: boolean;
  values: (number | null)[][];
  colors: string[];
  geo: ChartGeometry;
  xs: number[];
  shapes: SeriesPathShapes[];
  limitY: number | null;
  directLabels: DirectSeriesLabel[];
  axisPoints: number[];
  slot: number;
  barWidth: string;
}

function seriesColors(series: readonly PlotSeries[], variant: TrendVariant): string[] {
  const colors: string[] = [];
  let rank = 0;
  for (const entry of series) {
    colors.push(resolveSeriesColor(entry, entry.previous ? -1 : rank, variant));
    if (!entry.previous) rank += 1;
  }
  return colors;
}

function endLabels(series: readonly PlotSeries[], geo: ChartGeometry): DirectSeriesLabel[] {
  const items: DirectSeriesLabel[] = [];
  for (const [k, entry] of series.entries()) {
    const ys = geo.ys[k] ?? [];
    for (let i = ys.length - 1; i >= 0; i -= 1) {
      const y = ys[i];
      if (y !== null && y !== undefined) {
        items.push({ key: entry.key, label: entry.label, y, previous: entry.previous });
        break;
      }
    }
  }
  items.sort((a, b) => a.y - b.y);
  for (let i = 1; i < items.length; i += 1) {
    const prev = items[i - 1];
    const curr = items[i];
    if (prev && curr && curr.y - prev.y < 14) curr.y = Math.min(96, prev.y + 14);
  }
  return items;
}

export function buildTrendModel(options: {
  labels: readonly string[];
  series: readonly PlotSeries[];
  variant: TrendVariant;
  zero: boolean;
  limit?: ChartLimit;
}): TrendChartModel {
  const { labels, series, variant, zero, limit } = options;
  const count = labels.length;
  const spark = variant === "sparkline";
  const bars = variant === "bar";
  const values = series.map(entry =>
    Array.from({ length: count }, (_, i) => {
      const value = entry.values[i];
      return isFiniteNumber(value) ? value : null;
    })
  );
  const geo = computeTrendGeometry({ values, variant, zero, limitValue: limit?.value });
  const xs = Array.from({ length: count }, (_, i) => {
    if (bars) return ((i + 0.5) / Math.max(1, count)) * 100;
    return count > 1 ? (i / (count - 1)) * 100 : 50;
  });
  const shapes = geo.ys.map(ys => buildSeriesShapes(ys, xs, geo.zero));
  const limitY =
    !spark && limit && isFiniteNumber(limit.value) && geo.max !== geo.min
      ? Math.max(0, Math.min(100, ((geo.max - limit.value) / (geo.max - geo.min)) * 100))
      : null;
  const slot = 100 / Math.max(1, count);
  const group = slot * (count > 24 ? 0.72 : count > 12 ? 0.62 : 0.54);
  const each = group / Math.max(1, series.length);
  const axisPoints = [...new Set([0, Math.round(count / 2 - 0.5), count - 1])].filter(v => v >= 0);

  return {
    count,
    spark,
    bars,
    values,
    colors: seriesColors(series, variant),
    geo,
    xs,
    shapes,
    limitY,
    directLabels: bars || spark || geo.empty || series.length < 2 ? [] : endLabels(series, geo),
    axisPoints,
    slot,
    barWidth: `min(${each}%, 28px)`,
  };
}

/** Tooltip rows at one index: current rows by value descending, previous rows last. */
export function tooltipRows(
  series: readonly PlotSeries[],
  model: TrendChartModel,
  index: number
): TooltipSeriesRow[] {
  const rows: TooltipSeriesRow[] = [];
  for (const [k, entry] of series.entries()) {
    rows.push({
      key: entry.key,
      index: k,
      label: entry.label,
      previous: entry.previous,
      color: model.colors[k] ?? "var(--color-fg)",
      value: model.values[k]?.[index] ?? null,
    });
  }
  return rows.sort(
    (a, b) =>
      Number(a.previous) - Number(b.previous) ||
      (b.value ?? Number.NEGATIVE_INFINITY) - (a.value ?? Number.NEGATIVE_INFINITY)
  );
}

/** Pointer X ratio (0–1) to the nearest data index. */
export function indexAtRatio(ratio: number, count: number, bars: boolean): number | null {
  if (count === 0 || !isFiniteNumber(ratio)) return null;
  const clamped = Math.min(1, Math.max(0, ratio));
  const raw = bars ? Math.floor(clamped * count) : clamped * (count - 1);
  return Math.min(count - 1, Math.max(0, Math.round(bars ? Math.min(count - 1, raw) : raw)));
}
