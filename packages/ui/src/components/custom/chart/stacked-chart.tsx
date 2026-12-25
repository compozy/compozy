import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * AffectUI `breakdown-chart-clean.tsx` stacked-bar port: stacked vertical bars in neutral ink
 * alpha steps (`tokens.css` §viz), hover dim with a clamped breakdown tooltip, keyboard
 * inspection, and optional legend chips that toggle series. Nothing grows on first render.
 */
import type { RefObject } from "react";

import { cn } from "../../../lib/utils";
import { plotSizing, type ChartPlotHeight } from "./chart-layout";
import { useStackedChart } from "./hooks/use-stacked-chart";
import { useTooltipNudge } from "./hooks/use-tooltip-nudge";
import {
  buildStackedModel,
  stackedGapClass,
  stackedTooltipParts,
  type StackedChartModel,
  type StackedColumn,
} from "./stacked-chart-model";
import type { ChartSeries } from "./chart-types";
import { TrendYAxis } from "./trend-chart-axes";
import { plotAriaLabel } from "./trend-chart-model";

export interface StackedChartProps {
  labels: readonly string[];
  series: readonly ChartSeries[];
  format: (n: number) => string;
  axisFormat: (n: number) => string;
  height?: ChartPlotHeight;
  axis?: boolean | "x";
  tooltip: boolean;
  legend: boolean;
  label: string;
  emptyText: string;
  className?: string;
}

function StackedColumns({ model, active }: { model: StackedChartModel; active: number | null }) {
  const { columns, axisMax } = model;
  return (
    <div
      aria-hidden="true"
      className={cn("absolute inset-0 grid", stackedGapClass(columns.length))}
      data-slot="chart-stacks"
      style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(0, 1fr))` }}
    >
      {columns.map((column, index) => {
        const height = (column.total / axisMax) * 100;
        return (
          <span
            className={cn(
              "relative flex h-full items-end justify-center transition-opacity duration-150",
              active !== null && active !== index && "opacity-35"
            )}
            key={column.key}
          >
            {active === index ? (
              <span
                className="pointer-events-none absolute top-0 w-[min(22px,68%)] rounded-t-[3px] bg-surface-2/80"
                style={{ bottom: `${height}%` }}
              />
            ) : null}
            <span
              className="relative flex w-[min(22px,68%)] flex-col-reverse gap-px overflow-hidden rounded-t-[3px]"
              style={{ height: `${height}%` }}
            >
              {column.parts.map(part =>
                part.value > 0 ? (
                  <span
                    className="min-h-[2px] basis-0"
                    key={part.index}
                    style={{ flexGrow: part.value, backgroundColor: part.color }}
                  />
                ) : null
              )}
            </span>
          </span>
        );
      })}
    </div>
  );
}

function StackedTooltip({
  column,
  active,
  xPercent,
  flip,
  format,
  tipRef,
}: {
  column: StackedColumn | undefined;
  active: boolean;
  xPercent: number;
  flip: boolean;
  format: (n: number) => string;
  tipRef: RefObject<HTMLDivElement | null>;
}) {
  return (
    <div
      aria-atomic="true"
      aria-live="polite"
      className={cn(
        "pointer-events-none absolute top-0 z-20 w-max max-w-[min(260px,calc(100cqw-8px))] min-w-[min(156px,calc(100cqw-8px))] rounded-lg bg-popover px-2.5 py-2 shadow-pop transition-opacity duration-150",
        active ? "opacity-100" : "opacity-0"
      )}
      data-slot="chart-tooltip"
      ref={tipRef}
      role={active ? "status" : undefined}
      style={{
        left: `${xPercent}%`,
        transform: `translateX(calc(${flip ? "-100% - 14px" : "14px"} + var(--chart-tip-nudge, 0px)))`,
      }}
    >
      {active ? (
        <>
          <div className="flex items-center justify-between gap-4 text-meta font-medium text-fg-strong">
            <span className="min-w-0 wrap-anywhere">{column?.label}</span>
            <span className="shrink-0 tabular-nums">{format(column?.total ?? 0)}</span>
          </div>
          <ul className="m-0 mt-1 grid list-none gap-0.5 border-t border-line-soft p-0 pt-1">
            {stackedTooltipParts(column).map(part => (
              <li
                className="flex items-center gap-2 text-transcript-caption leading-5 text-muted-foreground"
                key={part.index}
              >
                <span
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ background: part.color }}
                />
                <span className="min-w-0 flex-1 wrap-anywhere">{part.label}</span>
                <span className="shrink-0 font-medium text-fg tabular-nums">
                  {format(part.value)}
                </span>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </div>
  );
}

function StackedXAxis({
  model,
  active,
  offset,
}: {
  model: StackedChartModel;
  active: number | null;
  offset: boolean;
}) {
  const count = model.columns.length;
  return (
    <div
      aria-hidden="true"
      className={cn(
        "relative h-4 min-w-0 text-transcript-caption leading-4 text-subtle",
        offset ? "col-start-2" : "col-start-1"
      )}
      data-slot="chart-x-axis"
    >
      {model.axisPoints.map(point => {
        const middle = point !== 0 && point !== count - 1;
        return (
          <span
            className={cn(
              "absolute top-0 max-w-[38%] truncate whitespace-nowrap",
              count > 12 && point === 0
                ? "translate-x-0"
                : count > 12 && point === count - 1
                  ? "-translate-x-full"
                  : "-translate-x-1/2",
              count > 12 && middle && "hidden @[320px]/chart:inline",
              active === point && "font-medium text-fg"
            )}
            key={`x-${point}`}
            style={{
              left:
                count > 12 && point === 0
                  ? "0%"
                  : count > 12 && point === count - 1
                    ? "100%"
                    : `${((point + 0.5) / Math.max(1, count)) * 100}%`,
            }}
          >
            {model.columns[point]?.label}
          </span>
        );
      })}
    </div>
  );
}

function StackedLegend({
  series,
  model,
  hidden,
  onToggle,
  onShowAll,
}: {
  series: readonly ChartSeries[];
  model: StackedChartModel;
  hidden: ReadonlySet<number>;
  onToggle: (index: number) => void;
  onShowAll: () => void;
}) {
  const locale = useLocale();
  return (
    <div
      aria-label={m.ui_content_chart_series({}, { locale })}
      className="flex flex-wrap items-center gap-1.5"
      role="group"
    >
      {series.map((entry, index) => {
        const visible = !hidden.has(index);
        return (
          <button
            aria-pressed={visible}
            className={cn(
              "inline-flex min-h-6 max-w-full cursor-pointer items-center gap-1.5 rounded-xs px-2 py-0.5 text-start text-transcript-caption font-medium transition-colors duration-base focus-visible:shadow-focus-ring focus-visible:outline-none",
              visible
                ? "bg-surface-2/70 text-fg-2 shadow-hairline-inset hover:bg-surface-2"
                : "bg-transparent text-muted-foreground line-through shadow-hairline-inset hover:bg-hover hover:text-fg"
            )}
            key={`${entry.label}:${model.colors[index] ?? ""}`}
            onClick={() => onToggle(index)}
            type="button"
          >
            <span
              aria-hidden="true"
              className="size-2 shrink-0 rounded-[2px]"
              style={{ background: model.colors[index] }}
            />
            <span className="min-w-0 wrap-anywhere">{entry.label}</span>
          </button>
        );
      })}
      {hidden.size > 0 ? (
        <button
          className="ms-auto min-h-6 cursor-pointer rounded-xs px-1 text-transcript-caption font-medium text-subtle transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={onShowAll}
          type="button"
        >
          {m.ui_content_show_all({}, { locale })}
        </button>
      ) : null}
    </div>
  );
}

export function StackedChart({
  labels,
  series,
  format,
  axisFormat,
  height = 160,
  axis,
  tooltip,
  legend,
  label,
  emptyText,
  className,
}: StackedChartProps) {
  const locale = useLocale();
  const sizing = plotSizing(height);
  const state = useStackedChart(labels.length, series.length);
  const model = buildStackedModel({ labels, series, hidden: state.hidden });
  const active = model.empty ? null : state.active;
  const count = model.columns.length;
  const xPercent = ((state.cur + 0.5) / Math.max(1, count)) * 100;
  const flip = xPercent > 50;
  const { rootRef, plotRef, tipRef } = useTooltipNudge({
    active: tooltip && active !== null,
    xPercent,
    flip,
    tagged: false,
  });
  const showY = axis === undefined || axis === true;
  const showX = axis !== false;
  const geo = { ys: [], zero: 100, min: 0, max: model.axisMax, empty: model.empty };

  return (
    <div
      className={cn(
        "@container/chart flex w-full min-w-0 flex-col gap-3 text-small-body text-fg tabular-nums select-none",
        className
      )}
      data-slot="chart"
      data-variant="stacked"
      ref={rootRef}
    >
      <div
        className={cn(
          "grid gap-y-2",
          showY ? "grid-cols-[auto_minmax(0,1fr)] gap-x-2.5" : "grid-cols-[minmax(0,1fr)]",
          sizing.gridClass
        )}
      >
        {showY ? <TrendYAxis axisFormat={axisFormat} geo={geo} /> : null}
        <div
          aria-label={plotAriaLabel(
            label,
            emptyText,
            model.empty,
            m.ui_content_columns({}, { locale }),
            locale
          )}
          className={cn(
            "relative min-w-0 touch-pan-y rounded-xs outline-none focus-visible:shadow-focus-ring",
            sizing.plotClass
          )}
          onBlur={state.clear}
          onKeyDown={state.onKeyDown}
          onPointerDown={state.onPointer}
          onPointerLeave={event => {
            if (event.pointerType === "mouse") state.clear();
          }}
          onPointerMove={state.onPointer}
          ref={plotRef}
          role="group"
          style={sizing.plotStyle}
          tabIndex={model.empty ? undefined : 0}
        >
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
            className="pointer-events-none absolute inset-x-0 top-full border-t border-line-soft"
          />
          {model.empty ? (
            <p className="absolute top-1/2 left-1/2 m-0 max-w-full -translate-x-1/2 -translate-y-1/2 truncate bg-card px-2.5 text-center text-meta text-subtle">
              {emptyText}
            </p>
          ) : (
            <StackedColumns active={active} model={model} />
          )}
          {tooltip && !model.empty ? (
            <StackedTooltip
              active={active !== null}
              column={model.columns[state.cur]}
              flip={flip}
              format={format}
              tipRef={tipRef}
              xPercent={xPercent}
            />
          ) : null}
        </div>
        {showX ? <StackedXAxis active={active} model={model} offset={showY} /> : null}
      </div>
      {legend && series.length > 1 ? (
        <StackedLegend
          hidden={state.hidden}
          model={model}
          onShowAll={state.showAll}
          onToggle={state.toggle}
          series={series}
        />
      ) : null}
    </div>
  );
}
