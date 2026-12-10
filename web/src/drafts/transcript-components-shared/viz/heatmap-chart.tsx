/**
 * AffectUI `tool-activity-clean.tsx` dot-grid heatmap port.
 *
 * Renders each series as a row and each label as a column of circular cells weighted against that
 * row's peak (`0.28 + 0.72 * (n / rowMax)`). Uses CompozyOS `--color-viz-cell` / neutral ink
 * (signal tone only when explicitly declared on a series). Supports 4-way keyboard arrow navigation
 * and hover cross-highlighting with zero first-view pop animation.
 */
import { useState, type KeyboardEvent } from "react";

import { cn } from "@compozy/ui";

import type { ChartSeries, NumericFormat } from "../types";
import { formatMetricValue, isFiniteNumber, safeFormat, toneColorVar } from "./format";

export interface HeatmapChartProps {
  labels: readonly string[];
  tooltipLabels?: readonly string[];
  series: readonly ChartSeries[];
  format?: NumericFormat;
  unit?: string;
  emptyText?: string;
  className?: string;
}

export function HeatmapChart({
  labels,
  tooltipLabels,
  series,
  format = "number",
  unit,
  emptyText = "No activity yet",
  className,
}: HeatmapChartProps) {
  const [active, setActive] = useState<{ r: number; c: number } | null>(null);
  const cols = labels.length;
  const rows = series.length;
  const empty = cols === 0 || rows === 0;

  const fmt = (n: number) => safeFormat(v => formatMetricValue(v, format, { unit }), n);

  const rowPeaks = series.map(s => {
    const nums = s.values.map(v => (isFiniteNumber(v) && v > 0 ? v : 0));
    return Math.max(1, ...nums);
  });

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (empty) return;
    const at = active ?? { r: 0, c: cols - 1 };
    const moves: Record<string, [number, number]> = {
      ArrowLeft: [0, -1],
      ArrowRight: [0, 1],
      ArrowUp: [-1, 0],
      ArrowDown: [1, 0],
    };
    const delta = moves[e.key];
    if (delta) {
      e.preventDefault();
      const [dr, dc] = active ? delta : [0, 0];
      setActive({
        r: Math.max(0, Math.min(rows - 1, at.r + dr)),
        c: Math.max(0, Math.min(cols - 1, at.c + dc)),
      });
    } else if (e.key === "Escape") {
      setActive(null);
    }
  };

  if (empty) {
    return (
      <div className="flex h-20 items-center justify-center rounded-md border border-dashed border-line-soft text-meta text-subtle">
        {emptyText}
      </div>
    );
  }

  const picked =
    active && active.r < rows && active.c < cols
      ? {
          seriesLabel: series[active.r]!.label,
          colLabel: (tooltipLabels ?? labels)[active.c] ?? labels[active.c] ?? "",
          value: isFiniteNumber(series[active.r]!.values[active.c])
            ? (series[active.r]!.values[active.c] as number)
            : 0,
          tone: series[active.r]!.tone,
        }
      : null;

  const step = cols > 12 ? 3 : cols > 7 ? 2 : 1;

  return (
    <div
      className={cn("relative flex w-full min-w-0 flex-col gap-2 tabular-nums", className)}
      data-slot="transcript-heatmap-chart"
    >
      <div
        aria-label="Activity dot-grid heatmap — use arrow keys to inspect cells"
        className="relative grid grid-cols-[minmax(68px,auto)_minmax(0,1fr)] gap-x-3 gap-y-1.5 rounded-xs outline-none focus-visible:shadow-focus-ring"
        onBlur={() => setActive(null)}
        onKeyDown={onKeyDown}
        onPointerLeave={() => setActive(null)}
        role="group"
        tabIndex={0}
      >
        {/* Row labels */}
        <div className="grid gap-y-2 py-0.5" style={{ gridTemplateRows: `repeat(${rows}, 20px)` }}>
          {series.map((s, r) => (
            <span
              className={cn(
                "flex items-center truncate text-transcript-caption transition-colors duration-100",
                active?.r === r ? "font-medium text-fg-strong" : "text-muted-foreground"
              )}
              key={`${s.label}-${r}`}
            >
              {s.label}
            </span>
          ))}
        </div>

        {/* Dot matrix */}
        <div className="relative min-w-0">
          <div
            className="grid items-center justify-items-center gap-y-2 py-0.5"
            style={{
              gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
              gridTemplateRows: `repeat(${rows}, 20px)`,
            }}
          >
            {series.map((s, r) => {
              const baseColor = toneColorVar(s.tone) ?? "var(--color-viz-cell)";
              return labels.map((colLabel, c) => {
                const raw = s.values[c];
                const n = isFiniteNumber(raw) && raw > 0 ? raw : 0;
                const isSelected = active?.r === r && active?.c === c;
                const isLit = active ? active.r === r || active.c === c : true;
                const alphaPct = Math.round((0.28 + 0.72 * (n / rowPeaks[r]!)) * 100);
                return (
                  <button
                    aria-label={`${s.label}, ${colLabel}: ${fmt(n)}`}
                    className="group relative flex size-5 cursor-pointer items-center justify-center rounded-full bg-transparent p-0 focus-visible:shadow-focus-ring focus-visible:outline-none"
                    key={`${r}-${c}`}
                    onFocus={() => setActive({ r, c })}
                    onPointerEnter={() => setActive({ r, c })}
                    type="button"
                  >
                    <span
                      className={cn(
                        "size-2.5 rounded-full transition-[transform,opacity] duration-150",
                        isSelected && "scale-135 ring-2 ring-card",
                        !isLit && "opacity-30"
                      )}
                      style={{
                        background:
                          n > 0
                            ? `color-mix(in srgb, ${baseColor} ${alphaPct}%, transparent)`
                            : "var(--color-viz-grid)",
                      }}
                    />
                  </button>
                );
              });
            })}
          </div>

          {picked && active ? (
            <div
              className="pointer-events-none absolute z-20 w-max min-w-[132px] rounded-lg bg-popover px-2.5 py-2 text-transcript-caption shadow-pop"
              role="status"
              style={{
                left: `${((active.c + 0.5) / cols) * 100}%`,
                top: `${((active.r + 0.5) / rows) * 100}%`,
                transform:
                  active.c > cols / 2
                    ? "translate(calc(-100% - 12px), -50%)"
                    : "translate(12px, -50%)",
              }}
            >
              <div className="font-medium text-fg-strong">{picked.seriesLabel}</div>
              <div className="mt-0.5 flex items-center justify-between gap-3 text-muted-foreground">
                <span>{picked.colLabel}</span>
                <span className="font-medium text-fg tabular-nums">{fmt(picked.value)}</span>
              </div>
            </div>
          ) : null}
        </div>

        {/* Column axis labels */}
        <div
          aria-hidden="true"
          className="col-start-2 grid text-center text-count leading-4 text-subtle"
          style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}
        >
          {labels.map((colLabel, c) => {
            const show = active ? active.c === c : (cols - 1 - c) % step === 0;
            return (
              <span
                className={cn(
                  "truncate",
                  !show && "invisible",
                  active?.c === c && "font-medium text-fg"
                )}
                key={`${colLabel}-${c}`}
              >
                {colLabel}
              </span>
            );
          })}
        </div>
      </div>
    </div>
  );
}
