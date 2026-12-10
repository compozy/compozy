/**
 * Unified `chart` node dispatcher for `ComponentBlockView`.
 * Routes `line | area | bar | sparkline` → `TrendChart`, `stacked` → `StackedChart`,
 * and `heatmap` → `HeatmapChart`, with an optional muted caption underneath.
 */
import type { ChartNode } from "../types";
import { HeatmapChart } from "./heatmap-chart";
import { StackedChart } from "./stacked-chart";
import { TrendChart } from "./trend-chart";

export function ChartNodeView({
  kind,
  labels,
  tooltipLabels,
  series,
  format,
  axisFormat,
  unit,
  zero = true,
  limit,
  caption,
  height,
  emptyText,
}: ChartNode["props"]) {
  // Enforce proposal cap (`<= 60` points, `<= 3` series for line/area/bar, `<= 5` for stacked/heatmap).
  const maxSeries = kind === "stacked" || kind === "heatmap" ? 5 : 3;
  const trimmedLabels = labels.slice(0, 60);
  const trimmedTooltipLabels = tooltipLabels?.slice(0, 60);
  const trimmedSeries = series.slice(0, maxSeries).map(s => ({
    ...s,
    values: s.values.slice(0, 60),
  }));

  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="component-block-chart">
      {kind === "stacked" ? (
        <StackedChart
          axisFormat={axisFormat}
          emptyText={emptyText}
          format={format}
          height={height}
          labels={trimmedLabels}
          series={trimmedSeries}
          tooltipLabels={trimmedTooltipLabels}
          unit={unit}
        />
      ) : kind === "heatmap" ? (
        <HeatmapChart
          emptyText={emptyText}
          format={format}
          labels={trimmedLabels}
          series={trimmedSeries}
          tooltipLabels={trimmedTooltipLabels}
          unit={unit}
        />
      ) : (
        <TrendChart
          axisFormat={axisFormat}
          emptyText={emptyText}
          format={format}
          height={height}
          labels={trimmedLabels}
          limit={limit}
          series={trimmedSeries}
          tooltipLabels={trimmedTooltipLabels}
          unit={unit}
          variant={kind}
          zero={zero}
        />
      )}
      {caption ? (
        <p className="m-0 text-meta leading-4 text-subtle [overflow-wrap:anywhere]">{caption}</p>
      ) : null}
    </div>
  );
}
