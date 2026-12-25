import * as m from "@compozy/i18n/messages/ui_content";
import { getLocale } from "@compozy/i18n";
/**
 * Pure layout model for `TrendChart`: values, ink, geometry, path shapes, the limit line,
 * end labels, and tooltip rows. Kept out of the component so rendering stays declarative.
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
import type { ChartPlotHeight } from "./chart-layout";
import type { ChartLimit, PlotSeries } from "./chart-types";

/** A name beside the right edge of the plot. */
export interface TrendEndLabel {
  key: string;
  label: string;
  y: number;
  kind: "current" | "previous" | "limit";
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
  endLabels: TrendEndLabel[];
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

/** The name of each series at its last drawn point. */
function seriesEndLabels(series: readonly PlotSeries[], geo: ChartGeometry): TrendEndLabel[] {
  const items: TrendEndLabel[] = [];
  for (const [k, entry] of series.entries()) {
    const ys = geo.ys[k] ?? [];
    for (let i = ys.length - 1; i >= 0; i -= 1) {
      const y = ys[i];
      if (y !== null && y !== undefined) {
        const kind = entry.previous ? "previous" : "current";
        items.push({ key: entry.key, label: entry.label, y, kind });
        break;
      }
    }
  }
  return items;
}

/** Distance between two neighbor labels, and the lowest label center, in percent of the plot. */
const END_LABEL_GAP = 14;
const END_LABEL_FLOOR = 96;

/** Moves labels that touch down, then moves the ones above the floor up to make room. */
function spreadEndLabels(items: readonly TrendEndLabel[]): TrendEndLabel[] {
  const spread = items.map(item => ({ ...item })).sort((a, b) => a.y - b.y);
  for (let i = 1; i < spread.length; i += 1) {
    const prev = spread[i - 1];
    const curr = spread[i];
    if (prev && curr && curr.y - prev.y < END_LABEL_GAP) {
      curr.y = Math.min(END_LABEL_FLOOR, prev.y + END_LABEL_GAP);
    }
  }
  for (let i = spread.length - 1; i > 0; i -= 1) {
    const prev = spread[i - 1];
    const curr = spread[i];
    if (prev && curr) prev.y = Math.min(prev.y, curr.y - END_LABEL_GAP);
  }
  return spread;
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
  const endLabels =
    bars || spark || geo.empty || series.length < 2 ? [] : seriesEndLabels(series, geo);
  if (limit && limitY !== null) {
    endLabels.push({ key: "limit", label: limit.label, y: limitY, kind: "limit" });
  }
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
    endLabels: spreadEndLabels(endLabels),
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

/** Plot height: the caller's height, or 36 px for sparklines and 152 px for the other variants. */
export function trendPlotHeight(
  height: ChartPlotHeight | undefined,
  spark: boolean
): ChartPlotHeight {
  return height ?? (spark ? 36 : 152);
}

/** Which axes the chart draws. Sparklines and axis-less charts use the compact tag tooltip. */
export function trendAxes(
  axis: boolean | "x" | undefined,
  spark: boolean
): { showX: boolean; showY: boolean; tagged: boolean } {
  const showY = axis === undefined ? !spark : axis === true;
  const showX = axis === undefined ? !spark : axis === true || axis === "x";
  return { showX, showY, tagged: spark || (!showX && !showY) };
}

/** The row the tooltip leads with (first current row with a value) and its plot Y in percent. */
export function tooltipLead(
  rows: readonly TooltipSeriesRow[],
  model: TrendChartModel,
  index: number
): { lead: TooltipSeriesRow | undefined; leadY: number } {
  const lead =
    rows.find(row => !row.previous && row.value !== null) ?? rows.find(row => row.value !== null);
  const leadY = lead ? (model.geo.ys[lead.index]?.[index] ?? 50) : 50;
  return { lead, leadY };
}

/** Accessible name for an inspectable plot: the empty text, or the keyboard hint. */
export function plotAriaLabel(
  label: string,
  emptyText: string,
  empty: boolean,
  unit: string,
  locale = getLocale()
) {
  return empty ? `${label}: ${emptyText}` : m.ui_content_inspect_plot({ label, unit }, { locale });
}

/** Tooltip anchor at one index: plot X in percent, the flip side, and the x label. */
export function trendPointer(model: TrendChartModel, labels: readonly string[], index: number) {
  const xPercent = model.xs[index] ?? 50;
  return { xPercent, flip: xPercent > 50, head: labels[index] ?? "" };
}
