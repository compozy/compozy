"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { cn } from "../../../lib/utils";
import { formatChartClock } from "./shared/format";
import { timeToX, type RunChartRange } from "./shared/time-scale";

const VIEW_WIDTH = 400;
const VIEW_HEIGHT = 72;
const TOP = 6;
const TICKS = [
  { share: 0, className: undefined },
  { share: 1 / 3, className: "-translate-x-1/2" },
  { share: 2 / 3, className: "-translate-x-1/2" },
  { share: 1, className: "-translate-x-full" },
] as const;

export interface RunCurveProps {
  /** Members at work at even steps, from the start to the end of the range. */
  counts: readonly number[];
  range: RunChartRange;
  /** The held moment. `null` follows the end of the range. */
  position: number | null;
  /** The end of the range is the present time, so its tick says "Now". */
  live: boolean;
  /** Accessible name of the slider. */
  label: string;
  /** The held moment in words. */
  valueText: string;
  onSeek: (at: number) => void;
  /** Escape gives the moment back. */
  onLive: () => void;
  /** A low curve for a bar. */
  compact?: boolean;
  className?: string;
}

/** The mean of each count and the counts next to it, so a short stop is no needle. */
function smooth(counts: readonly number[]): readonly number[] {
  return counts.map((_, index) => {
    const near = counts.slice(Math.max(0, index - 1), index + 2);
    return near.reduce((sum, count) => sum + count, 0) / near.length;
  });
}

function curvePath(counts: readonly number[]): string {
  const peak = Math.max(1, ...counts);
  const last = Math.max(1, counts.length - 1);
  let path = "";
  let before = { x: 0, y: 0 };
  for (const [index, count] of smooth(counts).entries()) {
    const point = {
      x: (index / last) * VIEW_WIDTH,
      y: VIEW_HEIGHT - (count / peak) * (VIEW_HEIGHT - TOP),
    };
    const to = `${point.x.toFixed(1)},${point.y.toFixed(1)}`;
    if (index === 0) path = `M${to}`;
    else {
      const middle = ((before.x + point.x) / 2).toFixed(1);
      path += `C${middle},${before.y.toFixed(1)} ${middle},${point.y.toFixed(1)} ${to}`;
    }
    before = point;
  }
  return path;
}

/** How many members worked at once. The curve is also the slider of the clock. */
export function RunCurve({
  counts,
  range,
  position,
  live,
  label,
  valueText,
  onSeek,
  onLive,
  compact = false,
  className,
}: RunCurveProps) {
  const locale = useLocale();
  const fillId = useId();
  const line = curvePath(counts);
  return (
    <div className={cn("flex flex-col gap-1.5", className)} data-slot="run-curve">
      <div className={cn("relative", compact ? "h-10" : "h-18")}>
        <svg
          aria-hidden="true"
          className="size-full overflow-visible"
          preserveAspectRatio="none"
          viewBox={`0 0 ${VIEW_WIDTH} ${VIEW_HEIGHT}`}
        >
          <defs>
            <linearGradient id={fillId} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor="var(--color-brand)" stopOpacity="0.28" />
              <stop offset="1" stopColor="var(--color-brand)" stopOpacity="0.02" />
            </linearGradient>
          </defs>
          {line ? (
            <path
              d={`${line}L${VIEW_WIDTH},${VIEW_HEIGHT}L0,${VIEW_HEIGHT}Z`}
              fill={`url(#${fillId})`}
            />
          ) : null}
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
            x2={VIEW_WIDTH}
            y1={VIEW_HEIGHT}
            y2={VIEW_HEIGHT}
          />
        </svg>
        {position === null ? null : (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 w-px bg-fg-strong"
            style={{ left: `${timeToX({ ...range, width: 100 }, position)}%` }}
          />
        )}
        <input
          aria-label={label}
          aria-valuetext={valueText}
          className="absolute inset-0 m-0 size-full cursor-crosshair touch-none appearance-none rounded-sm bg-transparent outline-none focus-visible:shadow-focus-ring [&::-moz-range-thumb]:h-full [&::-moz-range-thumb]:w-px [&::-moz-range-thumb]:border-0 [&::-moz-range-thumb]:bg-transparent [&::-webkit-slider-thumb]:h-10 [&::-webkit-slider-thumb]:w-px [&::-webkit-slider-thumb]:appearance-none"
          max={range.to}
          min={range.from}
          onChange={event => onSeek(Number(event.currentTarget.value))}
          onKeyDown={event => {
            if (event.key !== "Escape" || position === null) return;
            event.preventDefault();
            event.stopPropagation();
            onLive();
          }}
          step="any"
          type="range"
          value={position ?? range.to}
        />
      </div>
      <div aria-hidden="true" className="relative h-4 text-micro text-subtle tabular-nums">
        {TICKS.map(({ share, className: place }) => (
          <span
            className={cn("absolute top-0.5", place)}
            key={share}
            style={{ left: `${share * 100}%` }}
          >
            {share === 1 && live
              ? m.ui_run_charts_now({}, { locale })
              : formatChartClock(range.from + share * (range.to - range.from), locale)}
          </span>
        ))}
      </div>
    </div>
  );
}
