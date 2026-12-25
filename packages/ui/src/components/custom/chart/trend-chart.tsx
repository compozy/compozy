import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * AffectUI `trend-chart-clean.tsx` + `token-budget-clean.tsx` port: line, area, bar, and
 * sparkline in plain SVG and DOM (`viewBox 0 0 100 100`, non-scaling strokes).
 *
 * Craft rules: three y labels (max, middle, min), three x labels (first, middle, last), hairline
 * grid, dashed previous period, `null` gaps, hover guide with ringed points, a value tooltip that
 * stays inside the card, end labels beside the plot for two or more lines and for the limit, and
 * no first-render animation.
 */
import { cn } from "../../../lib/utils";
import type { TrendVariant } from "./chart-geometry";
import { plotSizing, type ChartPlotHeight } from "./chart-layout";
import type { ChartLimit, PlotSeries } from "./chart-types";
import { useChartHover } from "./hooks/use-chart-hover";
import { useTooltipNudge } from "./hooks/use-tooltip-nudge";
import { TrendXAxis, TrendYAxis } from "./trend-chart-axes";
import {
  buildTrendModel,
  plotAriaLabel,
  tooltipLead,
  tooltipRows,
  trendAxes,
  trendPlotHeight,
  trendPointer,
} from "./trend-chart-model";
import { TrendEndLabels, TrendTooltip } from "./trend-chart-overlays";
import { TrendPlotGuides, TrendPlotMarks } from "./trend-chart-plot";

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
  const locale = useLocale();
  const model = buildTrendModel({ labels, series, variant, zero, limit });
  const { spark, bars, geo, count } = model;
  const { showX, showY, tagged } = trendAxes(axis, spark);
  const hover = useChartHover(count, bars, geo.empty);
  const { xPercent, flip, head } = trendPointer(model, labels, hover.cur);
  const { rootRef, plotRef, tipRef } = useTooltipNudge({
    active: tooltip && !geo.empty && hover.active !== null,
    xPercent,
    flip,
    tagged,
  });

  const rows = tooltipRows(series, model, hover.cur);
  const { lead, leadY } = tooltipLead(rows, model, hover.cur);
  const sizing = plotSizing(trendPlotHeight(height, spark));
  const hasEndLabels = model.endLabels.length > 0;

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
      ref={rootRef}
    >
      {showY ? <TrendYAxis axisFormat={axisFormat} geo={geo} /> : null}

      <div className={cn("relative min-w-0", hasEndLabels && "pr-16 @[360px]/chart:pr-20")}>
        <div
          aria-label={plotAriaLabel(
            label,
            emptyText,
            geo.empty,
            m.ui_content_points({}, { locale }),
            locale
          )}
          className={cn(
            "relative min-w-0 touch-pan-y rounded-xs outline-none focus-visible:shadow-focus-ring",
            geo.empty ? "cursor-default" : "cursor-crosshair",
            sizing.plotClass
          )}
          onBlur={hover.clear}
          onKeyDown={hover.onKeyDown}
          onPointerDown={hover.onPointer}
          onPointerLeave={hover.onPointerLeave}
          onPointerMove={hover.onPointer}
          ref={plotRef}
          role="group"
          style={sizing.plotStyle}
          tabIndex={geo.empty ? undefined : 0}
        >
          <TrendPlotGuides grid={showX || showY} model={model} />
          <TrendPlotMarks
            active={hover.active}
            cur={hover.cur}
            emptyText={emptyText}
            label={label}
            limit={limit}
            model={model}
            series={series}
            variant={variant}
            xPercent={xPercent}
          />
          {hasEndLabels ? <TrendEndLabels items={model.endLabels} /> : null}
          {tooltip && !geo.empty ? (
            <TrendTooltip
              active={hover.active !== null}
              flip={flip}
              fmt={format}
              head={head}
              lead={lead}
              leadY={leadY}
              limit={limit}
              rows={rows}
              tagged={tagged}
              tipRef={tipRef}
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
