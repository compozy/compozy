import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * AffectUI `tool-activity-clean.tsx` dot-grid heatmap port. Each series is a row and each label
 * is a column. A cell's ink weight is `0.28 + 0.72 * (value / row peak)` of `--color-viz-cell`,
 * or of the row's signal tone when the series declares one. Four-way keyboard inspection and
 * cross-highlighting. Nothing pops on first render.
 */
import type { RefObject } from "react";

import { cn } from "../../../lib/utils";
import { isFiniteNumber, toneColorVar } from "./chart-format";
import type { ChartSeries } from "./chart-types";
import { useHeatmapCursor, type HeatmapCell } from "./hooks/use-heatmap-cursor";
import { useTooltipNudge } from "./hooks/use-tooltip-nudge";

export interface HeatmapChartProps {
  labels: readonly string[];
  series: readonly ChartSeries[];
  format: (n: number) => string;
  tooltip: boolean;
  label: string;
  emptyText: string;
  className?: string;
}

function cellValue(series: ChartSeries | undefined, column: number): number {
  const raw = series?.values[column];
  return isFiniteNumber(raw) && raw > 0 ? raw : 0;
}

function rowPeak(series: ChartSeries, count: number): number {
  let peak = 1;
  for (let column = 0; column < count; column += 1)
    peak = Math.max(peak, cellValue(series, column));
  return peak;
}

function HeatmapMatrix({
  labels,
  series,
  active,
}: {
  labels: readonly string[];
  series: readonly ChartSeries[];
  active: HeatmapCell | null;
}) {
  return (
    <div
      aria-hidden="true"
      className="grid items-center justify-items-center gap-y-2 py-0.5"
      style={{
        gridTemplateColumns: `repeat(${labels.length}, minmax(0, 1fr))`,
        gridTemplateRows: `repeat(${series.length}, 20px)`,
      }}
    >
      {series.map((entry, row) => {
        const ink = toneColorVar(entry.tone) ?? "var(--color-viz-cell)";
        const peak = rowPeak(entry, labels.length);
        return labels.map((columnLabel, column) => {
          const value = cellValue(entry, column);
          const selected = active?.row === row && active.column === column;
          const lit = active ? active.row === row || active.column === column : true;
          const alpha = Math.round((0.28 + 0.72 * (value / peak)) * 100);
          return (
            <span
              className="flex size-5 items-center justify-center"
              key={`${row}:${column}:${columnLabel}`}
            >
              <span
                className={cn(
                  "size-2.5 rounded-full transition-[transform,opacity] duration-150",
                  selected && "scale-135 ring-2 ring-card",
                  !lit && "opacity-30"
                )}
                style={{
                  background:
                    value > 0
                      ? `color-mix(in srgb, ${ink} ${alpha}%, transparent)`
                      : "var(--color-viz-grid)",
                }}
              />
            </span>
          );
        });
      })}
    </div>
  );
}

function HeatmapTooltip({
  tipRef,
  xPercent,
  labels,
  series,
  active,
  format,
}: {
  labels: readonly string[];
  series: readonly ChartSeries[];
  active: HeatmapCell | null;
  tipRef: RefObject<HTMLDivElement | null>;
  xPercent: number;
  format: (n: number) => string;
}) {
  return (
    <div
      ref={tipRef}
      aria-atomic="true"
      aria-live="polite"
      className={cn(
        "pointer-events-none absolute z-20 w-[min(12rem,calc(100cqw-8px))] wrap-anywhere rounded-lg bg-popover px-2.5 py-2 text-transcript-caption shadow-pop",
        !active && "opacity-0"
      )}
      data-slot="chart-tooltip"
      role={active ? "status" : undefined}
      style={{
        left: `${xPercent}%`,
        top: `${(((active?.row ?? 0) + 0.5) / Math.max(1, series.length)) * 100}%`,
        transform: `translate(calc(${xPercent > 50 ? "-100% - 14px" : "14px"} + var(--chart-tip-nudge, 0px)), -50%)`,
      }}
    >
      {active ? (
        <>
          <div className="font-medium text-fg-strong">{series[active.row]?.label}</div>
          <div className="mt-0.5 flex items-center justify-between gap-3 text-muted-foreground">
            <span>{labels[active.column]}</span>
            <span className="font-medium text-fg tabular-nums">
              {format(cellValue(series[active.row], active.column))}
            </span>
          </div>
        </>
      ) : null}
    </div>
  );
}

export function HeatmapChart({
  labels,
  series,
  format,
  tooltip,
  label,
  emptyText,
  className,
}: HeatmapChartProps) {
  const locale = useLocale();
  const columns = labels.length;
  const rows = series.length;
  const cursor = useHeatmapCursor(rows, columns);
  const { active } = cursor;
  const xPercent = active && columns > 0 ? ((active.column + 0.5) / columns) * 100 : 0;
  const { rootRef, plotRef, tipRef } = useTooltipNudge({
    active: tooltip && active !== null,
    xPercent,
    flip: xPercent > 50,
    tagged: false,
  });

  if (columns === 0 || rows === 0) {
    return (
      <div
        className={cn(
          "flex h-20 items-center justify-center rounded-md border border-dashed border-line-soft text-meta text-subtle",
          className
        )}
        data-slot="chart"
        data-variant="heatmap"
      >
        {emptyText}
      </div>
    );
  }

  const step = columns > 12 ? 3 : columns > 7 ? 2 : 1;

  return (
    <div
      ref={rootRef}
      className={cn(
        "@container/heatmap relative flex w-full min-w-0 flex-col gap-2 tabular-nums select-none",
        className
      )}
      data-slot="chart"
      data-variant="heatmap"
    >
      <div
        aria-label={m.ui_content_use_the_arrow_keys_to_inspect_cells({ label }, { locale })}
        className="relative grid grid-cols-[minmax(68px,auto)_minmax(0,1fr)] gap-x-3 gap-y-1.5 rounded-xs outline-none focus-visible:shadow-focus-ring"
        onBlur={cursor.clear}
        onKeyDown={cursor.onKeyDown}
        onPointerLeave={cursor.clear}
        role="group"
        tabIndex={0}
      >
        <div
          aria-hidden="true"
          className="grid min-w-0 max-w-[min(10rem,32cqw)] gap-y-2 py-0.5"
          style={{ gridTemplateRows: `repeat(${rows}, 20px)` }}
        >
          {series.map((entry, row) => (
            <span
              className={cn(
                "flex items-center truncate text-transcript-caption transition-colors duration-100",
                active?.row === row ? "font-medium text-fg-strong" : "text-muted-foreground"
              )}
              key={`${row}:${entry.label}`}
            >
              {entry.label}
            </span>
          ))}
        </div>

        <div
          ref={plotRef}
          className="relative min-w-0 cursor-crosshair"
          onPointerMove={cursor.onPointer}
        >
          <HeatmapMatrix active={active} labels={labels} series={series} />
          {tooltip ? (
            <HeatmapTooltip
              xPercent={xPercent}
              tipRef={tipRef}
              active={active}
              format={format}
              labels={labels}
              series={series}
            />
          ) : null}
        </div>

        <div
          aria-hidden="true"
          className="col-start-2 grid text-center text-count leading-4 text-subtle"
          style={{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }}
        >
          {labels.map((columnLabel, column) => (
            <span
              className={cn(
                "truncate",
                !(active ? active.column === column : (columns - 1 - column) % step === 0) &&
                  "invisible",
                active?.column === column && "font-medium text-fg"
              )}
              key={`${column}:${columnLabel}`}
            >
              {columnLabel}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
}
