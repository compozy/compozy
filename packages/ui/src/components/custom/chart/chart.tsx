import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * Plain-SVG chart for transcript components and product surfaces. One component draws
 * `line | area | bar | sparkline` (trend), `stacked`, and `heatmap`. Ink comes from
 * `tokens.css` §viz. Nothing animates on first render.
 */
import { resolveChartFormatter } from "./chart-format";
import { expandPlotSeries } from "./chart-geometry";
import type { ChartPlotHeight } from "./chart-layout";
import type { ChartFormat, ChartKind, ChartLimit, ChartSeries } from "./chart-types";
import { HeatmapChart } from "./heatmap-chart";
import { StackedChart } from "./stacked-chart";
import { TrendChart } from "./trend-chart";

export interface ChartProps {
  kind: ChartKind;
  /** X labels, one per value. Transcript blocks cap them at 60; product surfaces may pass more. */
  labels: readonly string[];
  /** Series in draw order. Transcript blocks cap them at 3, or 7 heatmap rows. */
  series: readonly ChartSeries[];
  /** Tooltip value format: a named format or a caller formatter. */
  format?: ChartFormat;
  /** Y axis label format. Defaults to the compact form of `format`. */
  axisFormat?: ChartFormat;
  /** Dashed reference line with its label. Trend kinds only. */
  limit?: ChartLimit;
  /** `sm` 96 px, `md` 152 px, a px number, or `fill` to grow with the parent. */
  height?: "sm" | "md" | ChartPlotHeight;
  /** Names the chart for assistive technology. */
  ariaLabel: string;
  tooltip?: boolean;
  /** Toggleable series chips under a stacked chart. */
  legend?: boolean;
  /** `false` hides both axes, `"x"` keeps only the X axis. Sparklines hide axes by default. */
  axis?: boolean | "x";
  /** Starts the Y scale at zero. Defaults to `true`. */
  zero?: boolean;
  emptyText?: string;
  className?: string;
}

function plotHeight(kind: ChartKind, height: ChartProps["height"]): ChartPlotHeight | undefined {
  if (height === "sm") return 96;
  if (height === "md") return 152;
  if (height !== undefined) return height;
  return kind === "sparkline" ? 36 : kind === "stacked" ? 160 : 152;
}

export function Chart({
  kind,
  labels,
  series,
  format,
  axisFormat,
  limit,
  height,
  ariaLabel,
  tooltip = true,
  legend = true,
  axis,
  zero = true,
  emptyText: providedEmptyText,
  className,
}: ChartProps) {
  const locale = useLocale();
  const emptyText =
    providedEmptyText === undefined ? m.ui_content_no_data_yet({}, { locale }) : providedEmptyText;
  const valueFormat = resolveChartFormatter(format, false, locale);
  const tickFormat = resolveChartFormatter(axisFormat ?? format, true, locale);

  if (kind === "heatmap") {
    return (
      <HeatmapChart
        className={className}
        emptyText={emptyText}
        format={valueFormat}
        label={ariaLabel}
        labels={labels}
        series={series}
        tooltip={tooltip}
      />
    );
  }
  if (kind === "stacked") {
    return (
      <StackedChart
        axis={axis}
        axisFormat={tickFormat}
        className={className}
        emptyText={emptyText}
        format={valueFormat}
        height={plotHeight(kind, height)}
        label={ariaLabel}
        labels={labels}
        legend={legend}
        series={series}
        tooltip={tooltip}
      />
    );
  }
  return (
    <TrendChart
      axis={axis}
      axisFormat={tickFormat}
      className={className}
      emptyText={emptyText}
      format={valueFormat}
      height={plotHeight(kind, height)}
      label={ariaLabel}
      labels={labels}
      limit={limit}
      series={expandPlotSeries(series, locale)}
      tooltip={tooltip}
      variant={kind}
      zero={zero}
    />
  );
}
