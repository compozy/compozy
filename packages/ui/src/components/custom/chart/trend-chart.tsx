/**
 * AffectUI `trend-chart-clean.tsx` + `token-budget-clean.tsx` port: line, area, bar, and
 * sparkline in plain SVG and DOM (`viewBox 0 0 100 100`, non-scaling strokes).
 *
 * Craft rules: three y labels (max, middle, min), three x labels (first, middle, last), hairline
 * grid, dashed previous period, `null` gaps, hover guide with ringed points, a value tooltip that
 * stays inside the card, direct end labels for two or more lines, and no first-render animation.
 */
import { cn } from "../../../lib/utils";
import type { TrendVariant } from "./chart-geometry";
import { plotSizing, type ChartPlotHeight } from "./chart-layout";
import type { ChartLimit, PlotSeries } from "./chart-types";
import { useChartHover } from "./hooks/use-chart-hover";
import { useTooltipNudge } from "./hooks/use-tooltip-nudge";
import { TrendXAxis, TrendYAxis } from "./trend-chart-axes";
import { buildTrendModel, tooltipRows } from "./trend-chart-model";
import { TrendBars, TrendLines, TrendLonePoints } from "./trend-chart-marks";
import {
  TrendDirectLabels,
  TrendHoverMarker,
  TrendLimitLine,
  TrendTooltip,
} from "./trend-chart-overlays";

export interface TrendChartProps {
  labels: readonly string[];
  series: readonly PlotSeries[];
  variant: TrendVariant;
  format: (n: number) => string;
  axisFormat: (n: number) => string;
  height?: ChartPlotHeight;
  axis?: boolean | "x";
  tooltip: boolean;
  zero: boolean;
  limit?: ChartLimit;
  label: string;
  emptyText: string;
  className?: string;
}

export function TrendChart({
  labels,
  series,
  variant,
  format,
  axisFormat,
  height,
  axis,
  tooltip,
  zero,
  limit,
  label,
  emptyText,
  className,
}: TrendChartProps) {
  const model = buildTrendModel({ labels, series, variant, zero, limit });
  const { spark, bars, geo, count } = model;
  const showY = axis === undefined ? !spark : axis === true;
  const showX = axis === undefined ? !spark : axis === true || axis === "x";
  const tagged = spark || (!showX && !showY);
  const hover = useChartHover(count, bars, geo.empty);
  const xPercent = model.xs[hover.cur] ?? 50;
  const flip = xPercent > 50;
  const refs = useTooltipNudge({ active: hover.active !== null, xPercent, flip, tagged });

  const rows = tooltipRows(series, model, hover.cur);
  const lead =
    rows.find(row => !row.previous && row.value !== null) ?? rows.find(row => row.value !== null);
  const leadY = lead ? (geo.ys[lead.index]?.[hover.cur] ?? 50) : 50;
  const sizing = plotSizing(height ?? (spark ? 36 : 152));
  const hasEndLabels = model.directLabels.length > 0;

  return (
    <div
      className={cn(
        "@container/chart relative grid w-full min-w-0 text-small-body text-fg tabular-nums select-none",
        showY
          ? "grid-cols-[auto_minmax(0,1fr)] gap-x-2.5 gap-y-2"
          : "grid-cols-[minmax(0,1fr)] gap-y-2",
        sizing.gridClass,
        className
      )}
      data-slot="chart"
      data-variant={variant}
      ref={refs.rootRef}
    >
      {showY ? <TrendYAxis axisFormat={axisFormat} geo={geo} /> : null}

      <div className={cn("relative min-w-0", hasEndLabels && "pr-16 @[360px]/chart:pr-20")}>
        <div
          aria-label={
            geo.empty
              ? `${label}: ${emptyText}`
              : `${label}. Use the left and right arrow keys to inspect points.`
          }
          className={cn(
            "relative min-w-0 touch-pan-y rounded-xs outline-none focus-visible:shadow-focus-ring",
            geo.empty ? "cursor-default" : "cursor-crosshair",
            sizing.plotClass
          )}
          onBlur={hover.clear}
          onKeyDown={hover.onKeyDown}
          onPointerDown={hover.onPointer}
          onPointerLeave={event => {
            if (event.pointerType === "mouse") hover.clear();
          }}
          onPointerMove={hover.onPointer}
          ref={refs.plotRef}
          role="group"
          style={sizing.plotStyle}
          tabIndex={geo.empty ? undefined : 0}
        >
          {!spark && (showX || showY) ? (
            <>
              <span
                aria-hidden="true"
                className="pointer-events-none absolute inset-x-0 top-0 border-t border-viz-grid"
              />
              <span
                aria-hidden="true"
                className="pointer-events-none absolute inset-x-0 top-1/2 border-t border-viz-grid"
              />
              <span
                aria-hidden="true"
                className="pointer-events-none absolute inset-x-0 top-full border-t border-viz-grid"
              />
            </>
          ) : null}
          {!spark && geo.min < 0 && geo.max > 0 ? (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 border-t border-line-strong"
              style={{ top: `${geo.zero}%` }}
            />
          ) : null}
          {model.limitY !== null && limit ? (
            <TrendLimitLine label={limit.label} limitY={model.limitY} />
          ) : null}

          {geo.empty ? (
            <p className="absolute top-1/2 left-1/2 m-0 max-w-full -translate-x-1/2 -translate-y-1/2 truncate bg-card px-2.5 text-center text-meta text-subtle">
              {emptyText}
            </p>
          ) : bars ? (
            <TrendBars active={hover.active} limit={limit} model={model} series={series} />
          ) : (
            <TrendLines
              label={label}
              model={model}
              series={series}
              variant={variant === "bar" ? "line" : variant}
            />
          )}

          {!bars && !geo.empty ? (
            <>
              <TrendLonePoints model={model} series={series} />
              <TrendHoverMarker
                active={hover.active !== null}
                colors={model.colors}
                cur={hover.cur}
                series={series}
                spark={spark}
                xPercent={xPercent}
                ys={geo.ys}
              />
            </>
          ) : null}
          {hasEndLabels ? <TrendDirectLabels items={model.directLabels} /> : null}
          {tooltip && !geo.empty ? (
            <TrendTooltip
              active={hover.active !== null}
              flip={flip}
              fmt={format}
              head={labels[hover.cur] ?? ""}
              lead={lead}
              leadY={leadY}
              limit={limit}
              rows={rows}
              tagged={tagged}
              tipRef={refs.tipRef}
              xPercent={xPercent}
            />
          ) : null}
        </div>
      </div>

      {showX ? (
        <TrendXAxis endLabels={hasEndLabels} labels={labels} model={model} offset={showY} />
      ) : null}
    </div>
  );
}
