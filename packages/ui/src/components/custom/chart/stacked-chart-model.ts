/**
 * Pure layout model for `StackedChart`: per-column parts, totals, the nice axis maximum, and
 * the tooltip rows of one column.
 */
import { isFiniteNumber, niceMax } from "./chart-format";
import { resolveStackedColor } from "./chart-geometry";
import type { ChartSeries } from "./chart-types";

export interface StackedPart {
  index: number;
  label: string;
  value: number;
  color: string;
}

export interface StackedColumn {
  key: string;
  label: string;
  parts: StackedPart[];
  total: number;
}

export interface StackedChartModel {
  colors: string[];
  columns: StackedColumn[];
  axisMax: number;
  empty: boolean;
  /** Column indexes that carry an X label: all of them up to 12 columns, else first/middle/last. */
  axisPoints: number[];
}

export function buildStackedModel(options: {
  labels: readonly string[];
  series: readonly ChartSeries[];
  hidden: ReadonlySet<number>;
}): StackedChartModel {
  const { labels, series, hidden } = options;
  const colors = series.map((entry, index) => resolveStackedColor(entry, index));
  let max = 0;
  const columns = labels.map((label, column) => {
    const parts: StackedPart[] = [];
    let total = 0;
    for (const [index, entry] of series.entries()) {
      const raw = entry.values[column];
      const value = hidden.has(index) || !isFiniteNumber(raw) || raw <= 0 ? 0 : raw;
      total += value;
      parts.push({ index, label: entry.label, value, color: colors[index] ?? "var(--color-fg)" });
    }
    max = Math.max(max, total);
    return { key: `${column}:${label}`, label, parts, total };
  });
  const count = columns.length;
  const empty = count === 0 || max <= 0;
  const axisPoints =
    count <= 12
      ? columns.map((_, column) => column)
      : [...new Set([0, Math.round(count / 2 - 0.5), count - 1])];
  return { colors, columns, axisMax: empty ? 1 : niceMax(max), empty, axisPoints };
}

/** Visible parts of one column, largest first. */
export function stackedTooltipParts(column: StackedColumn | undefined): StackedPart[] {
  const parts: StackedPart[] = [];
  for (const part of column?.parts ?? []) {
    if (part.value > 0) parts.push(part);
  }
  return parts.sort((a, b) => b.value - a.value);
}

/** Column gap that keeps dense day ranges readable. */
export function stackedGapClass(count: number): string {
  if (count > 45) return "gap-px";
  if (count > 20) return "gap-0.5";
  if (count > 12) return "gap-1";
  return "gap-1.5";
}
