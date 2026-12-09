/**
 * AffectUI `trend-chart-clean.tsx` + `token-budget-clean.tsx` limit-line port.
 *
 * Plain SVG (`viewBox="0 0 100 100"`, `preserveAspectRatio="none"`, `vectorEffect="non-scaling-stroke"`):
 * - Four variants: `line`, `area`, `bar`, `sparkline`.
 * - CompozyOS `tokens.css` §viz monochrome ink by default; dashed `--color-viz-other` for `previous`;
 *   signal tone only when a series explicitly carries that state or exceeds `limit`.
 * - Zero first-view draw/grow animation; overlays live in `./trend-chart-overlays`.
 */
import { useId, useMemo, type KeyboardEvent, type PointerEvent } from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries, NumericFormat } from "../types";
import { computeTrendGeometry, limitToneColor } from "./chart-helpers";
import { formatMetricValue, safeFormat } from "./format";
import {
  barSlot,
  directLabelsFor,
  keyboardTarget,
  leadRow,
  leadYFor,
  limitYFor,
  makeXOf,
  plotHeightFor,
  pointerIndex,
  resolveAxes,
  seriesColors,
  seriesShapesFor,
  seriesValues,
  tooltipHead,
  tooltipRows,
  useActiveIndex,
  useTooltipNudge,
  type TrendLimit,
  type TrendVariant,
} from "./trend-chart-model";
import { TrendDirectLabels, TrendTooltipOverlay } from "./trend-chart-overlays";
import {
  TrendBody,
  TrendGuides,
  TrendPlotSurface,
  TrendXAxis,
  TrendYAxis,
} from "./trend-chart-plot";

export interface TrendChartProps {
  labels: readonly string[];
  tooltipLabels?: readonly string[];
  series: readonly ChartSeries[];
  variant?: TrendVariant;
  format?: NumericFormat;
  axisFormat?: NumericFormat;
  unit?: string;
  height?: number;
  axis?: boolean | "x";
  tooltip?: boolean;
  zero?: boolean;
  limit?: TrendLimit;
  label?: string;
  emptyText?: string;
  className?: string;
}

export function TrendChart({
  labels,
  tooltipLabels,
  series,
  variant = "line",
  format = "number",
  axisFormat,
  unit,
  height,
  axis,
  tooltip = true,
  zero = true,
  limit,
  label = "Chart",
  emptyText = "No data yet",
  className,
}: TrendChartProps) {
  const uid = useId().replace(/:/gu, "");
  const { spark, bars, showX, showY, tagged } = resolveAxes(variant, axis);
  const count = labels.length;

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const yAxisFormat = axisFormat ?? format;
  const axisFmt = (n: number) =>
    safeFormat(v => formatMetricValue(v, yAxisFormat, { compactAxis: true }), n);

  const vals = useMemo(() => seriesValues(series, count), [series, count]);
  const colors = useMemo(() => seriesColors(series, variant), [series, variant]);
  const geo = useMemo(
    () => computeTrendGeometry({ values: vals, variant, zero, limitValue: limit?.value }),
    [vals, variant, zero, limit?.value]
  );
  const xOf = makeXOf(bars, count);
  const shapes = useMemo(() => seriesShapesFor(geo, bars, count), [geo, bars, count]);

  const { active, cur, setHover } = useActiveIndex(geo.empty, count);
  const flip = xOf(cur) > 50;
  const { rootRef, plotRef, tipRef, nudge } = useTooltipNudge({
    active,
    xPercent: xOf(cur),
    flip,
    tagged,
  });

  const directLabels = useMemo(
    () => directLabelsFor({ bars, spark, geo, series, colors }),
    [bars, spark, geo, series, colors]
  );

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (count === 0 || geo.empty) return;
    const next = keyboardTarget(e.key, active, count);
    if (next === undefined) return;
    setHover(next);
    e.preventDefault();
  };
  const hoverAt = (e: PointerEvent<HTMLDivElement>) =>
    setHover(pointerIndex(e.clientX, e.currentTarget.getBoundingClientRect(), bars, count));

  const limitY = limitYFor(spark, limit, geo);
  const overColor = limitToneColor("warning");
  const rows = tooltipRows(series, colors, vals, cur);
  const lead = leadRow(rows);
  const plotHeight = plotHeightFor(height, spark);
  const hasEndLabels = directLabels.length > 0;

  return (
    <div
      className={cn(
        "@container/chart relative grid w-full min-w-0 select-none text-small-body text-fg tabular-nums",
        showY
          ? "grid-cols-[auto_minmax(0,1fr)] gap-x-2.5 gap-y-2"
          : "grid-cols-[minmax(0,1fr)] gap-y-2",
        className
      )}
      data-slot="transcript-trend-chart"
      data-variant={variant}
      ref={rootRef}
    >
      {showY ? <TrendYAxis axisFmt={axisFmt} geo={geo} plotHeight={plotHeight} /> : null}

      <div className={cn("relative min-w-0", hasEndLabels && "pr-16 @[360px]/chart:pr-20")}>
        <TrendPlotSurface
          empty={geo.empty}
          emptyText={emptyText}
          height={plotHeight}
          label={label}
          onKeyDown={onKeyDown}
          onLeave={() => setHover(null)}
          onPointer={hoverAt}
          ref={plotRef}
        >
          <TrendGuides
            axes={showX || showY}
            geo={geo}
            limit={limit}
            limitY={limitY}
            overColor={overColor}
            spark={spark}
          />
          <TrendBody
            barProps={{
              active,
              colors,
              geo,
              limit,
              limitY,
              overColor,
              series,
              vals,
              ...barSlot(count, series.length),
            }}
            bars={bars}
            empty={geo.empty}
            emptyText={emptyText}
            lineProps={{
              colors,
              filled: variant === "area" || spark,
              series,
              shapes,
              spark,
              uid,
            }}
            overlayProps={{
              active: active !== null,
              colors,
              cur,
              series,
              shapes,
              spark,
              xPercent: xOf(cur),
              ys: geo.ys,
            }}
          />
          {hasEndLabels ? <TrendDirectLabels items={directLabels} /> : null}
          {tooltip && !geo.empty ? (
            <TrendTooltipOverlay
              active={active !== null}
              flip={flip}
              fmt={fmt}
              head={tooltipHead(tooltipLabels, labels, cur)}
              lead={lead}
              leadY={leadYFor(lead, geo, cur)}
              limit={limit}
              nudge={nudge}
              rows={rows}
              tagged={tagged}
              tipRef={tipRef}
              xPercent={xOf(cur)}
            />
          ) : null}
        </TrendPlotSurface>
      </div>

      {showX ? (
        <TrendXAxis
          bars={bars}
          className={cn(
            showY ? "col-start-2" : "col-start-1",
            hasEndLabels && "mr-16 @[360px]/chart:mr-20"
          )}
          labels={labels}
          xOf={xOf}
        />
      ) : null}
    </div>
  );
}
