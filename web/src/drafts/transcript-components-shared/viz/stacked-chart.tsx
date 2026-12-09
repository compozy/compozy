/**
 * AffectUI `breakdown-chart-clean.tsx` stacked-bar port.
 *
 * Stacked vertical bars using neutral CompozyOS ink alpha steps (`tokens.css` §viz), interactive
 * hover dim (`opacity-35`) with clamped breakdown popover, keyboard navigation, and toggleable
 * legend chips (never hiding the last visible series). Zero first-view grow animation.
 */
import { useMemo, useState, type KeyboardEvent } from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries, NumericFormat } from "../types";
import { resolveStackedColor } from "./chart-helpers";
import { formatMetricValue, isFiniteNumber, niceMax, safeFormat } from "./format";

export interface StackedChartProps {
  labels: readonly string[];
  tooltipLabels?: readonly string[];
  series: readonly ChartSeries[];
  format?: NumericFormat;
  axisFormat?: NumericFormat;
  unit?: string;
  height?: number;
  emptyText?: string;
  className?: string;
}

export function StackedChart({
  labels,
  tooltipLabels,
  series,
  format = "number",
  axisFormat,
  unit,
  height = 160,
  emptyText = "No data yet",
  className,
}: StackedChartProps) {
  const [hidden, setHidden] = useState<ReadonlySet<number>>(() => new Set());
  const [hoverIndex, setHoverIndex] = useState<number | null>(null);

  const colors = useMemo(
    () => series.map((s, i) => resolveStackedColor(s, i)),
    [series]
  );

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);
  const axisFmt = (n: number) =>
    safeFormat(
      v => formatMetricValue(v, axisFormat ?? format, { compactAxis: true }),
      n
    );

  const columns = useMemo(
    () =>
      labels.map((label, colIndex) => {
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
      }),
    [labels, tooltipLabels, series, hidden, colors]
  );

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

  const hovered = hoverIndex !== null ? columns[hoverIndex] ?? null : null;
  const flipTip = hoverIndex !== null && (hoverIndex + 0.5) / Math.max(1, columns.length) > 0.5;

  return (
    <div
      className={cn("@container/stacked flex w-full min-w-0 flex-col gap-3 tabular-nums", className)}
      data-slot="transcript-stacked-chart"
    >
      <div className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2.5 gap-y-2">
        <div
          aria-hidden="true"
          className="-my-2 flex flex-col justify-between text-right text-transcript-caption leading-4 text-subtle"
          style={{ height: height + 16 }}
        >
          {!empty
            ? ticks.map((t, i) => (
                <span className="whitespace-nowrap" key={i}>
                  {axisFmt(t)}
                </span>
              ))
            : null}
        </div>

        <div
          aria-label="Stacked breakdown chart — use arrow keys to inspect columns"
          className="relative min-w-0 outline-none focus-visible:shadow-focus-ring"
          onBlur={() => setHoverIndex(null)}
          onKeyDown={onKeyDown}
          onPointerLeave={() => setHoverIndex(null)}
          role="group"
          style={{ height }}
          tabIndex={empty ? undefined : 0}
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

          {empty ? (
            <p className="absolute top-1/2 left-1/2 m-0 -translate-x-1/2 -translate-y-1/2 bg-card px-2.5 text-meta text-subtle">
              {emptyText}
            </p>
          ) : (
            <div
              className="absolute inset-0 grid gap-1.5"
              style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(0, 1fr))` }}
            >
              {columns.map((col, colIndex) => {
                const isActive = hoverIndex === colIndex;
                const isDim = hoverIndex !== null && !isActive;
                const heightPct = (col.total / axisMax) * 100;
                return (
                  <button
                    aria-label={`${col.tipLabel}: ${fmt(col.total)}`}
                    className={cn(
                      "relative flex h-full cursor-pointer items-end justify-center rounded-xs bg-transparent p-0 transition-opacity duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
                      isDim && "opacity-35"
                    )}
                    key={`${col.label}-${colIndex}`}
                    onFocus={() => setHoverIndex(colIndex)}
                    onPointerEnter={() => setHoverIndex(colIndex)}
                    type="button"
                  >
                    {isActive ? (
                      <span
                        aria-hidden="true"
                        className="pointer-events-none absolute top-0 w-[min(22px,68%)] rounded-t-[3px] bg-surface-2/80"
                        style={{ bottom: `${heightPct}%` }}
                      />
                    ) : null}
                    <span
                      className="relative flex w-[min(22px,68%)] flex-col-reverse gap-px overflow-hidden rounded-t-[3px]"
                      style={{ height: `${heightPct}%` }}
                    >
                      {col.parts.map(part =>
                        part.value > 0 ? (
                          <span
                            className="min-h-[2px] basis-0"
                            key={part.index}
                            style={{ flexGrow: part.value, background: part.color }}
                          />
                        ) : null
                      )}
                    </span>
                  </button>
                );
              })}
            </div>
          )}

          {hovered && hoverIndex !== null ? (
            <div
              className="pointer-events-none absolute top-0 z-20 w-max min-w-[156px] max-w-[min(260px,calc(100cqw-8px))] rounded-lg bg-popover px-2.5 py-2 shadow-pop"
              role="status"
              style={{
                left: `${((hoverIndex + 0.5) / columns.length) * 100}%`,
                transform: flipTip ? "translateX(calc(-100% - 14px))" : "translateX(14px)",
              }}
            >
              <div className="flex items-center justify-between gap-4 text-meta font-medium text-fg-strong">
                <span className="truncate">{hovered.tipLabel}</span>
                <span className="shrink-0 tabular-nums">{fmt(hovered.total)}</span>
              </div>
              <ul className="m-0 mt-1 grid list-none gap-0.5 border-t border-line-soft p-0 pt-1">
                {[...hovered.parts]
                  .filter(p => p.value > 0)
                  .sort((a, b) => b.value - a.value)
                  .map(part => (
                    <li
                      className="flex items-center gap-2 text-transcript-caption leading-5 text-muted-foreground"
                      key={part.index}
                    >
                      <span
                        className="size-2 shrink-0 rounded-[2px]"
                        style={{ background: part.color }}
                      />
                      <span className="min-w-0 flex-1 truncate">{part.label}</span>
                      <span className="shrink-0 font-medium text-fg tabular-nums">
                        {fmt(part.value)}
                      </span>
                    </li>
                  ))}
              </ul>
            </div>
          ) : null}
        </div>

        <div
          aria-hidden="true"
          className="col-start-2 grid gap-1.5 text-center text-transcript-caption leading-4 text-subtle"
          style={{ gridTemplateColumns: `repeat(${Math.max(1, columns.length)}, minmax(0, 1fr))` }}
        >
          {columns.map((col, idx) => (
            <span
              className={cn(
                "truncate transition-colors duration-100",
                hoverIndex === idx && "font-medium text-fg"
              )}
              key={`${col.label}-${idx}`}
            >
              {col.label}
            </span>
          ))}
        </div>
      </div>

      {/* Toggleable legend chips from `breakdown-chart-clean.tsx` */}
      {series.length > 1 ? (
        <div
          aria-label="Chart series — toggle visibility"
          className="flex flex-wrap items-center gap-1.5"
          role="group"
        >
          {series.map((s, i) => {
            const visible = !hidden.has(i);
            return (
              <button
                aria-pressed={visible}
                className={cn(
                  "inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-xs px-2 text-transcript-caption font-medium transition-opacity duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
                  visible
                    ? "bg-surface-2/70 text-fg-2 shadow-hairline-inset hover:bg-surface-2"
                    : "bg-transparent text-faint line-through opacity-60 shadow-hairline-inset hover:opacity-85"
                )}
                key={`${s.label}-${i}`}
                onClick={() => toggleSeries(i)}
                type="button"
              >
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-[2px]"
                  style={{ background: colors[i] }}
                />
                <span className="truncate">{s.label}</span>
              </button>
            );
          })}
          {hidden.size > 0 ? (
            <button
              className="ml-auto cursor-pointer text-transcript-caption font-medium text-subtle transition-colors hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
              onClick={() => setHidden(new Set())}
              type="button"
            >
              Show all
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
