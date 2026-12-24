"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";

import { cn } from "../../../lib/utils";
import type { RunSpanState, RunTimelineSpan } from "./run-timeline-model";
import { spanStateWord } from "./run-timeline-text";
import { runChartColor, type RunChartColor } from "./shared/chart-color";
import { formatChartClock } from "./shared/format";
import { timeToX, type RunChartRange } from "./shared/time-scale";

export type RunTimelineStripSpan = Omit<RunTimelineSpan, "lane">;

export interface RunTimelineStripProps {
  spans: readonly RunTimelineStripSpan[];
  range: RunChartRange;
  /** Color of the work, for example the color of the group. */
  color: RunChartColor;
  /** Past time that the reader looks at. Later work fades. */
  position?: number;
  /** An open work period gets a bright end while the run is live. */
  live?: boolean;
  /** Accessible name. Without it the strip is decoration, for a row that already tells its state. */
  label?: string;
  className?: string;
}

const STATE_CLASS: Record<RunSpanState, string | undefined> = {
  work: undefined,
  wait: "bg-[repeating-linear-gradient(135deg,var(--color-indicator)_0_1px,transparent_1px_5px)]",
  attention: "bg-attn",
  failed: "bg-destructive",
};
const MIN_SHARE = 0.8;

/** The periods of one lane in a single row. It has only inline elements, so it fits in a button. */
export function RunTimelineStrip({
  spans,
  range,
  color,
  position,
  live = false,
  label,
  className,
}: RunTimelineStripProps) {
  const locale = useLocale();
  const scale = { ...range, width: 100 };
  return (
    <span
      aria-hidden={label ? undefined : true}
      aria-label={label}
      className={cn("relative block h-3 min-w-0", className)}
      data-slot="run-timeline-strip"
      role={label ? "img" : undefined}
    >
      <span className="absolute inset-x-0 top-1/2 h-px bg-line-soft" />
      {spans.map(span => {
        const end = span.to ?? range.to;
        if (end <= range.from || span.from > range.to) return null;
        const left = Math.min(timeToX(scale, span.from), 100 - MIN_SHARE);
        const width = Math.max(MIN_SHARE, timeToX(scale, end) - left);
        const what = span.label ?? spanStateWord(span.state, locale);
        const start = formatChartClock(span.from, locale);
        return (
          <span
            className={cn(
              "absolute inset-y-0 min-w-1 overflow-hidden rounded-xs transition-opacity duration-base ease-out",
              STATE_CLASS[span.state],
              live && span.to === null && span.state === "work" && "border-r-2 border-fg-strong",
              position !== undefined && span.from > position && "opacity-15"
            )}
            data-state={span.state}
            key={span.id}
            style={{
              left: `${left}%`,
              width: `${width}%`,
              background: span.state === "work" ? runChartColor(color) : undefined,
            }}
            title={
              span.to === null
                ? m.ui_run_charts_strip_span_open({ label: what, start }, { locale })
                : m.ui_run_charts_strip_span(
                    { label: what, start, end: formatChartClock(span.to, locale) },
                    { locale }
                  )
            }
          />
        );
      })}
      {position === undefined ? null : (
        <span
          className="absolute -inset-y-1 w-px bg-fg-strong"
          style={{ left: `${timeToX(scale, position)}%` }}
        />
      )}
    </span>
  );
}
