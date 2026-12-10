import { useState, type KeyboardEvent } from "react";

import type { ChartSeries, NumericFormat } from "../types";
import { resolveStackedColor } from "../viz/chart-helpers";
import { formatMetricValue, isFiniteNumber, niceMax, safeFormat } from "../viz/format";

/** Column totals, legend toggles, and hover/keyboard inspection for the stacked chart draft. */
export function useStackedChart({
  labels,
  tooltipLabels,
  series,
  format,
  axisFormat,
  unit,
}: {
  labels: readonly string[];
  tooltipLabels?: readonly string[];
  series: readonly ChartSeries[];
  format: NumericFormat;
  axisFormat?: NumericFormat;
  unit?: string;
}) {
  const [hidden, setHidden] = useState<ReadonlySet<number>>(() => new Set());
  const [hoverIndex, setHoverIndex] = useState<number | null>(null);

  const colors = series.map((s, i) => resolveStackedColor(s, i));

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const axisFmt = (n: number) =>
    safeFormat(v => formatMetricValue(v, axisFormat ?? format, { compactAxis: true }), n);

  const columns = labels.map((label, colIndex) => {
    const parts = series.map((s, seriesIndex) => {
      const raw = s.values[colIndex];
      const val = isFiniteNumber(raw) && raw > 0 ? raw : 0;
      return {
        index: seriesIndex,
        label: s.label,
        value: hidden.has(seriesIndex) ? 0 : val,
        color: colors[seriesIndex]!,
      };
    });
    const total = parts.reduce((sum, p) => sum + p.value, 0);
    return {
      label,
      tipLabel: tooltipLabels?.[colIndex] ?? label,
      parts,
      total,
    };
  });

  const maxVal = Math.max(0, ...columns.map(c => c.total));
  const empty = columns.length === 0 || maxVal <= 0;
  const axisMax = empty ? 1 : niceMax(maxVal);
  const ticks = [axisMax, axisMax / 2, 0];

  const toggleSeries = (index: number) => {
    setHidden(prev => {
      const next = new Set(prev);
      if (next.has(index)) {
        next.delete(index);
      } else if (next.size < series.length - 1) {
        next.add(index);
      }
      return next;
    });
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (empty) return;
    const from = hoverIndex ?? -1;
    if (e.key === "ArrowRight") setHoverIndex(Math.min(columns.length - 1, from + 1));
    else if (e.key === "ArrowLeft") setHoverIndex(Math.max(0, from <= 0 ? 0 : from - 1));
    else if (e.key === "Escape") setHoverIndex(null);
    else return;
    e.preventDefault();
  };

  const hovered = hoverIndex !== null ? (columns[hoverIndex] ?? null) : null;
  const flipTip = hoverIndex !== null && (hoverIndex + 0.5) / Math.max(1, columns.length) > 0.5;

  return {
    hidden,
    setHidden,
    hoverIndex,
    setHoverIndex,
    colors,
    columns,
    fmt,
    axisFmt,
    empty,
    axisMax,
    ticks,
    toggleSeries,
    onKeyDown,
    hovered,
    flipTip,
  };
}
