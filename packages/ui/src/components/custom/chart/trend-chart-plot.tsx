/**
 * Plot layers for `TrendChart`: the hairline grid, the zero line, the limit line, and the marks
 * (empty text, bars, or lines with lone points and the hover marker).
 */
import { cn } from "../../../lib/utils";
import type { TrendVariant } from "./chart-geometry";
import type { ChartLimit, PlotSeries } from "./chart-types";
import type { TrendChartModel } from "./trend-chart-model";
import { TrendBars, TrendLines, TrendLonePoints } from "./trend-chart-marks";
import { TrendHoverMarker, TrendLimitLine } from "./trend-chart-overlays";

const GRID_LINE = "pointer-events-none absolute inset-x-0 border-t border-viz-grid";

export function TrendPlotGuides({
  model,
  grid,
  limit,
}: {
  model: TrendChartModel;
  grid: boolean;
  limit: ChartLimit | undefined;
}) {
  const { spark, geo, limitY } = model;
  return (
    <>
      {grid && !spark ? (
        <>
          <span aria-hidden="true" className={cn(GRID_LINE, "top-0")} />
          <span aria-hidden="true" className={cn(GRID_LINE, "top-1/2")} />
          <span aria-hidden="true" className={cn(GRID_LINE, "top-full")} />
        </>
      ) : null}
      {!spark && geo.min < 0 && geo.max > 0 ? (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 border-t border-line-strong"
          style={{ top: `${geo.zero}%` }}
        />
      ) : null}
      {limitY !== null && limit ? <TrendLimitLine label={limit.label} limitY={limitY} /> : null}
    </>
  );
}

export function TrendPlotMarks({
  model,
  series,
  variant,
  label,
  emptyText,
  limit,
  active,
  cur,
  xPercent,
}: {
  model: TrendChartModel;
  series: readonly PlotSeries[];
  variant: TrendVariant;
  label: string;
  emptyText: string;
  limit: ChartLimit | undefined;
  active: number | null;
  cur: number;
  xPercent: number;
}) {
  if (model.geo.empty) {
    return (
      <p className="absolute top-1/2 left-1/2 m-0 max-w-full -translate-x-1/2 -translate-y-1/2 truncate bg-card px-2.5 text-center text-meta text-subtle">
        {emptyText}
      </p>
    );
  }
  if (model.bars) {
    return <TrendBars active={active} limit={limit} model={model} series={series} />;
  }
  return (
    <>
      <TrendLines
        label={label}
        model={model}
        series={series}
        variant={variant === "bar" ? "line" : variant}
      />
      <TrendLonePoints model={model} series={series} />
      <TrendHoverMarker
        active={active !== null}
        colors={model.colors}
        cur={cur}
        series={series}
        spark={model.spark}
        xPercent={xPercent}
        ys={model.geo.ys}
      />
    </>
  );
}
