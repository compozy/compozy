import { useId, type KeyboardEvent, type PointerEvent } from "react";

import type { ChartSeries, NumericFormat } from "../types";
import { computeTrendGeometry, limitToneColor } from "../viz/chart-helpers";
import { formatMetricValue, safeFormat } from "../viz/format";
import {
  directLabelsFor,
  keyboardTarget,
  leadRow,
  limitYFor,
  makeXOf,
  plotHeightFor,
  pointerIndex,
  resolveAxes,
  seriesColors,
  seriesShapesFor,
  seriesValues,
  tooltipRows,
  type TrendLimit,
  type TrendVariant,
} from "../viz/trend-chart-model";
import { useActiveIndex } from "./use-active-index";
import { useTooltipNudge } from "./use-tooltip-nudge";

/** Series math, hover and keyboard inspection, and tooltip placement for the trend chart draft. */
export function useTrendChart(options: {
  labels: readonly string[];
  series: readonly ChartSeries[];
  variant: TrendVariant;
  format: NumericFormat;
  axisFormat?: NumericFormat;
  unit?: string;
  height?: number;
  axis?: boolean | "x";
  zero: boolean;
  limit?: TrendLimit;
}) {
  const { labels, series, variant, format, axisFormat, unit, height, axis, zero, limit } = options;
  const uid = useId().replace(/:/gu, "");
  const { spark, bars, showX, showY, tagged } = resolveAxes(variant, axis);
  const count = labels.length;

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const yAxisFormat = axisFormat ?? format;
  const axisFmt = (n: number) =>
    safeFormat(v => formatMetricValue(v, yAxisFormat, { compactAxis: true }), n);

  const vals = seriesValues(series, count);
  const colors = seriesColors(series, variant);
  const geo = computeTrendGeometry({ values: vals, variant, zero, limitValue: limit?.value });
  const xOf = makeXOf(bars, count);
  const shapes = seriesShapesFor(geo, bars, count);

  const { active, cur, setHover } = useActiveIndex(geo.empty, count);
  const xPercent = xOf(cur);
  const flip = xPercent > 50;
  const { rootRef, plotRef, tipRef } = useTooltipNudge({ active, xPercent, flip, tagged });

  const directLabels = directLabelsFor({ bars, spark, geo, series, colors });

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (count === 0 || geo.empty) return;
    const next = keyboardTarget(e.key, active, count);
    if (next === undefined) return;
    setHover(next);
    e.preventDefault();
  };
  const hoverAt = (e: PointerEvent<HTMLDivElement>) =>
    setHover(pointerIndex(e.clientX, e.currentTarget.getBoundingClientRect(), bars, count));

  const rows = tooltipRows(series, colors, vals, cur);

  return {
    uid,
    spark,
    bars,
    showX,
    showY,
    tagged,
    count,
    fmt,
    axisFmt,
    vals,
    colors,
    geo,
    xOf,
    shapes,
    active,
    cur,
    setHover,
    xPercent,
    flip,
    rootRef,
    plotRef,
    tipRef,
    directLabels,
    onKeyDown,
    hoverAt,
    limitY: limitYFor(spark, limit, geo),
    overColor: limitToneColor("warning"),
    rows,
    lead: leadRow(rows),
    plotHeight: plotHeightFor(height, spark),
  };
}
