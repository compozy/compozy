"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { cn } from "../../../lib/utils";
import { useRunCurve } from "./hooks/use-run-curve";
import { CURVE_H, CURVE_W, curvePath } from "./run-curve-model";
import { formatChartClock } from "./shared/format";
import { timeToX, type RunChartRange } from "./shared/time-scale";

export interface RunCurveProps {
  /** How many worked at each step. The steps are equal, from the first to the last time. */
  counts: readonly number[];
  /** First and last time of the axis, in epoch milliseconds. */
  range: RunChartRange;
  /** Accessible name of the slider. */
  label: string;
  /** The moment in words, for example "15:07, 6 members working". */
  valueText: string;
  /** The moment that the reader looks at. `null` is the newest one. The caller keeps it. */
  position: number | null;
  /** A press, a drag or an arrow key selects a moment. */
  onSeek: (at: number) => void;
  /** Escape goes back to the newest moment. */
  onLive: () => void;
  /** The pointer passes over a moment without a press. `null` means that it left. */
  onPreview?: (at: number | null) => void;
  /** The range ends now, so its last label is a word. */
  live?: boolean;
  /** A low curve without clock labels, for a bar. */
  compact?: boolean;
  className?: string;
}

const TICKS = [0, 1 / 3, 2 / 3, 1] as const;

function CurveClock({ range, live }: { range: RunChartRange; live: boolean }) {
  const locale = useLocale();
  return (
    <span
      aria-hidden="true"
      className="relative block h-4 text-micro text-muted-foreground tabular-nums"
    >
      {TICKS.map(share => (
        <span
          className={cn(
            "absolute top-0.5",
            share === 1 && "-translate-x-full",
            share > 0 && share < 1 && "-translate-x-1/2"
          )}
          key={share}
          style={{ left: `${share * 100}%` }}
        >
          {share === 1 && live
            ? m.ui_run_charts_curve_now({}, { locale })
            : formatChartClock(range.from + share * (range.to - range.from), locale)}
        </span>
      ))}
    </span>
  );
}

/** How many worked at once. The curve is also a slider that looks back at one moment. */
export function RunCurve({
  counts,
  range,
  label,
  valueText,
  position,
  onSeek,
  onLive,
  onPreview,
  live = false,
  compact = false,
  className,
}: RunCurveProps) {
  const fill = useId();
  const line = curvePath(counts);
  const slider = useRunCurve({ range, position, onSeek, onLive, onPreview });
  return (
    <div className={cn("flex min-w-0 flex-col gap-1.5", className)} data-slot="run-curve">
      <div
        {...slider}
        aria-label={label}
        aria-valuemax={range.to}
        aria-valuemin={range.from}
        aria-valuenow={position ?? range.to}
        aria-valuetext={valueText}
        className={cn(
          "relative cursor-crosshair touch-pan-y rounded-sm outline-none focus-visible:shadow-focus-ring",
          compact ? "h-10" : "h-18"
        )}
        role="slider"
        tabIndex={0}
      >
        <svg
          aria-hidden="true"
          className="block size-full overflow-visible"
          preserveAspectRatio="none"
          viewBox={`0 0 ${CURVE_W} ${CURVE_H}`}
        >
          <defs>
            <linearGradient id={fill} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor="var(--color-brand)" stopOpacity="0.28" />
              <stop offset="1" stopColor="var(--color-brand)" stopOpacity="0.02" />
            </linearGradient>
          </defs>
          <path d={`${line}L${CURVE_W},${CURVE_H}L0,${CURVE_H}Z`} fill={`url(#${fill})`} />
          <path
            className="fill-none stroke-brand"
            d={line}
            strokeLinejoin="round"
            strokeWidth="1.5"
            vectorEffect="non-scaling-stroke"
          />
          <line
            className="stroke-line"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
            x1="0"
            x2={CURVE_W}
            y1={CURVE_H}
            y2={CURVE_H}
          />
        </svg>
        {position === null ? null : (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 w-px bg-fg-strong"
            data-slot="run-curve-moment"
            style={{ left: `${timeToX({ ...range, width: 100 }, position)}%` }}
          />
        )}
      </div>
      {compact ? null : <CurveClock live={live} range={range} />}
    </div>
  );
}
