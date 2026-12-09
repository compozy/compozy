/**
 * Pure layout, interaction, and series math for `TrendChart`, plus its two state hooks.
 * Split from `trend-chart.tsx` so the component stays a thin composition of plot layers.
 */
import { useLayoutEffect, useRef, useState } from "react";

import type { ChartSeries } from "../types";
import {
  buildSeriesShapes,
  computeTooltipNudge,
  resolveSeriesColor,
  type ChartGeometry,
  type SeriesPathShapes,
} from "./chart-helpers";
import { isFiniteNumber } from "./format";
import type { DirectSeriesLabel, TooltipSeriesRow } from "./trend-chart-overlays";

export type TrendVariant = "line" | "area" | "bar" | "sparkline";
export type TrendLimit = { value: number; label: string };

export interface TrendAxes {
  spark: boolean;
  bars: boolean;
  showX: boolean;
  showY: boolean;
  /** Compact chart without axes: the tooltip hugs the point. */
  tagged: boolean;
}

export function resolveAxes(variant: TrendVariant, axis: boolean | "x" | undefined): TrendAxes {
  const spark = variant === "sparkline";
  const showY = axis === undefined ? !spark : axis === true;
  const showX = axis === undefined ? !spark : axis === true || axis === "x";
  return { spark, bars: variant === "bar", showX, showY, tagged: spark || (!showX && !showY) };
}

export function seriesValues(series: readonly ChartSeries[], count: number): (number | null)[][] {
  return series.map(s =>
    Array.from({ length: count }, (_, i) =>
      isFiniteNumber(s.values?.[i]) ? (s.values[i] as number) : null
    )
  );
}

/** `previous` series take the dashed ink; the others take ink steps in order. */
export function seriesColors(series: readonly ChartSeries[], variant: TrendVariant): string[] {
  let idx = 0;
  return series.map(s => {
    const color = resolveSeriesColor(s, s.previous ? -1 : idx, variant);
    if (!s.previous) idx += 1;
    return color;
  });
}

/** Maps a point index to its 0–100 x position (bar slots are centered). */
export function makeXOf(bars: boolean, count: number): (i: number) => number {
  return i => {
    if (bars) return ((i + 0.5) / Math.max(1, count)) * 100;
    return count > 1 ? (i / (count - 1)) * 100 : 50;
  };
}

function clampIndex(i: number | null, count: number): number | null {
  if (i == null || !isFiniteNumber(i) || count === 0) return null;
  return Math.min(count - 1, Math.max(0, Math.round(i)));
}

export function pointerIndex(
  clientX: number,
  box: DOMRect,
  bars: boolean,
  count: number
): number | null {
  const ratio = Math.min(1, Math.max(0, (clientX - box.left) / (box.width || 1)));
  return clampIndex(
    bars ? Math.min(count - 1, Math.floor(ratio * count)) : ratio * (count - 1),
    count
  );
}

/** Next inspected index for a key press; `undefined` when the key is not a chart key. */
export function keyboardTarget(
  key: string,
  active: number | null,
  count: number
): number | null | undefined {
  const from = active ?? (key === "ArrowLeft" ? count : -1);
  switch (key) {
    case "ArrowRight":
      return Math.min(count - 1, from + 1);
    case "ArrowLeft":
      return Math.max(0, from - 1);
    case "Home":
      return 0;
    case "End":
      return count - 1;
    case "Escape":
      return null;
    default:
      return undefined;
  }
}

export function plotHeightFor(height: number | undefined, spark: boolean): number {
  return height ?? (spark ? 36 : 152);
}

export function barSlot(count: number, seriesCount: number): { slot: number; barW: string } {
  const slot = 100 / Math.max(1, count);
  const group = slot * (count > 24 ? 0.72 : count > 12 ? 0.62 : 0.54);
  const each = group / Math.max(1, seriesCount);
  return { slot, barW: `min(${each}%, 28px)` };
}

export function limitYFor(
  spark: boolean,
  limit: TrendLimit | undefined,
  geo: ChartGeometry
): number | null {
  if (spark || !limit || !isFiniteNumber(limit.value) || geo.max === geo.min) return null;
  return Math.max(0, Math.min(100, ((geo.max - limit.value) / (geo.max - geo.min)) * 100));
}

export interface BarSpec {
  isNeg: boolean;
  topPct: number;
  heightPct: number;
  background: string;
}

/** One bar: grows from the zero line; the part above `limit` takes the over-limit color. */
export function barSpec(options: {
  y: number;
  rawValue: number | null | undefined;
  geo: ChartGeometry;
  limit?: TrendLimit;
  limitY: number | null;
  previous: boolean;
  color: string;
  overColor: string;
}): BarSpec {
  const { y, rawValue, geo, limit, limitY, previous, color, overColor } = options;
  const heightPct = Math.max(0.8, Math.abs(geo.zero - y));
  const isOverLimit =
    limitY !== null && limit && isFiniteNumber(rawValue) && rawValue > limit.value && !previous;
  const cutPct =
    isOverLimit && heightPct > 0
      ? Math.max(0, Math.min(100, ((geo.zero - limitY) / heightPct) * 100))
      : 100;
  return {
    isNeg: y > geo.zero,
    topPct: Math.min(y, geo.zero),
    heightPct,
    background: isOverLimit
      ? `linear-gradient(to top, ${color} ${cutPct}%, ${overColor} ${cutPct}%)`
      : color,
  };
}

/** End-of-line series labels, pushed apart so they never overlap. */
export function directLabelsFor(options: {
  bars: boolean;
  spark: boolean;
  geo: ChartGeometry;
  series: readonly ChartSeries[];
  colors: readonly string[];
}): DirectSeriesLabel[] {
  const { bars, spark, geo, series, colors } = options;
  if (bars || spark || geo.empty || series.length < 2) return [];
  const items: DirectSeriesLabel[] = [];
  series.forEach((s, k) => {
    const ys = geo.ys[k] ?? [];
    for (let i = ys.length - 1; i >= 0; i -= 1) {
      if (ys[i] !== null) {
        items.push({
          key: k,
          label: s.label,
          y: ys[i]!,
          previous: Boolean(s.previous),
          color: colors[k]!,
        });
        break;
      }
    }
  });
  items.sort((a, b) => a.y - b.y);
  for (let i = 1; i < items.length; i += 1) {
    const prev = items[i - 1]!;
    const curr = items[i]!;
    if (curr.y - prev.y < 14) curr.y = Math.min(96, prev.y + 14);
  }
  return items;
}

/** Tooltip rows at `cur`: current series first, then by value. */
export function tooltipRows(
  series: readonly ChartSeries[],
  colors: readonly string[],
  vals: readonly (readonly (number | null)[])[],
  cur: number
): TooltipSeriesRow[] {
  return series
    .map((s, k) => ({
      key: k,
      label: s.label,
      previous: Boolean(s.previous),
      color: colors[k]!,
      value: vals[k]?.[cur] ?? null,
    }))
    .sort(
      (a, b) =>
        Number(a.previous) - Number(b.previous) || (b.value ?? -Infinity) - (a.value ?? -Infinity)
    );
}

export function tooltipHead(
  tooltipLabels: readonly string[] | undefined,
  labels: readonly string[],
  cur: number
): string {
  return (tooltipLabels ?? labels)[cur] ?? labels[cur] ?? "";
}

export function leadRow(rows: readonly TooltipSeriesRow[]): TooltipSeriesRow | undefined {
  return rows.find(r => !r.previous && r.value !== null) ?? rows.find(r => r.value !== null);
}

export function leadYFor(
  lead: TooltipSeriesRow | undefined,
  geo: ChartGeometry,
  cur: number
): number {
  return lead && geo.ys[lead.key]?.[cur] != null ? geo.ys[lead.key]![cur]! : 50;
}

/** First, middle, and last x-axis tick indexes, without duplicates. */
export function axisPointsFor(count: number): number[] {
  return [0, Math.round(count / 2 - 0.5), count - 1].filter(
    (v, i, arr) => v >= 0 && arr.indexOf(v) === i
  );
}

export function xTickTranslateClass(i: number, count: number, bars: boolean): string {
  if (bars || count <= 1) return "-translate-x-1/2";
  if (i === 0) return "translate-x-0";
  return i === count - 1 ? "-translate-x-full" : "-translate-x-1/2";
}

export function seriesShapesFor(
  geo: ChartGeometry,
  bars: boolean,
  count: number
): SeriesPathShapes[] {
  const xOf = makeXOf(bars, count);
  return geo.ys.map(ys => buildSeriesShapes(ys, xOf, geo.zero));
}

/**
 * Hovered/focused point. `cur` keeps the last shown index after the pointer leaves, so the
 * tooltip fades out in place.
 */
export function useActiveIndex(empty: boolean, count: number) {
  const [hover, setHover] = useState<number | null>(null);
  const [shownIndex, setShownIndex] = useState(0);
  const active = empty ? null : hover;
  if (active !== null && active !== shownIndex) setShownIndex(active);
  const cur = Math.min(shownIndex, Math.max(0, count - 1));
  return { active, cur, setHover };
}

/** Measures the tooltip after layout and nudges it back inside the chart root. */
export function useTooltipNudge(options: {
  active: number | null;
  xPercent: number;
  flip: boolean;
  tagged: boolean;
}) {
  const { active, xPercent, flip, tagged } = options;
  const rootRef = useRef<HTMLDivElement>(null);
  const plotRef = useRef<HTMLDivElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const [nudge, setNudge] = useState(0);

  useLayoutEffect(() => {
    const root = rootRef.current;
    const plot = plotRef.current;
    const tip = tipRef.current;
    if (!root || !plot || !tip || active === null) return;
    const next = computeTooltipNudge({
      rootRect: root.getBoundingClientRect(),
      plotRect: plot.getBoundingClientRect(),
      tipWidth: tip.offsetWidth,
      xPercent,
      flip,
      gap: tagged ? 8 : 14,
      margin: tagged ? 0 : 4,
    });
    if (next !== nudge) setNudge(next);
  });

  return { rootRef, plotRef, tipRef, nudge };
}
