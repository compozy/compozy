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
  /** An open period gets a bright end while the run is live. */
  live?: boolean;
  /** Writes the label inside a period that has room. */
  showLabels?: boolean;
  className?: string;
}

const STATE_CLASS: Record<RunSpanState, string> = {
  work: "",
  wait: "bg-[repeating-linear-gradient(135deg,var(--color-indicator)_0_1px,transparent_1px_5px)]",
  attention: "bg-attn",
  failed: "bg-destructive",
};
/** A label needs this share of the strip. */
const LABEL_MIN_SHARE = 18;
const MIN_SHARE = 0.8;

/** The periods of one lane in a single row, for a list or a card. */
export function RunTimelineStrip({
  spans,
  range,
  color,
  position,
  live = false,
  showLabels = false,
  className,
}: RunTimelineStripProps) {
  const locale = useLocale();
  const scale = { ...range, width: 100 };
  return (
    <div className={cn("relative h-3 min-w-0", className)} data-slot="run-timeline-strip">
      <span aria-hidden="true" className="absolute inset-x-0 top-1/2 h-px bg-line-soft" />
      <ul className="m-0 list-none p-0">
        {spans.map(span => {
          const end = span.to ?? range.to;
          if (end <= range.from || span.from > range.to) return null;
          const left = timeToX(scale, span.from);
          const width = Math.max(MIN_SHARE, timeToX(scale, end) - left);
          const label = span.label ?? spanStateWord(span.state, locale);
          const start = formatChartClock(span.from, locale);
          const text =
            span.to === null
              ? m.ui_run_charts_strip_span_open({ label, start }, { locale })
              : m.ui_run_charts_strip_span(
                  { label, start, end: formatChartClock(span.to, locale) },
                  { locale }
                );
          return (
            <li
              className={cn(
                "absolute inset-y-0 flex min-w-1 items-center overflow-hidden rounded-xs transition-opacity duration-base ease-out",
                STATE_CLASS[span.state],
                live && span.to === null && span.state === "work" && "border-r-2 border-fg-strong",
                position !== undefined && span.from > position && "opacity-15"
              )}
              data-state={span.state}
              key={span.id}
              style={{
                left: `${Math.min(left, 100 - MIN_SHARE)}%`,
                width: `${width}%`,
                background: span.state === "work" ? runChartColor(color) : undefined,
              }}
              title={text}
            >
              <span className="sr-only">{text}</span>
              {showLabels && width > LABEL_MIN_SHARE ? (
                <span aria-hidden="true" className="truncate px-2 text-meta text-fg-strong">
                  {label}
                </span>
              ) : null}
            </li>
          );
        })}
      </ul>
      {position === undefined ? null : (
        <span
          aria-hidden="true"
          className="absolute -inset-y-1 w-px bg-fg-strong"
          style={{ left: `${timeToX(scale, position)}%` }}
        />
      )}
    </div>
  );
}
