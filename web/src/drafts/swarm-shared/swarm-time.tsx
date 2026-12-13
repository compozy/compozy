/**
 * Pinned-clock time display components built around `SWARM_NOW_MS` and `@compozy/ui`
 * `formatAbsoluteTime`. The formatters live in `swarm-time-format.ts`.
 *
 * Exports:
 * - `PinnedElapsed`: compact elapsed duration ("48m", "3h 14m") with absolute tooltip on hover/focus.
 * - `PinnedRelative`: relative age ("8 min ago", "retired 12 min ago" via `prefix`) with absolute tooltip.
 * - `AttentionRelativeTime`: attention-queue wrapper around `PinnedRelative`.
 * - `FeedClockTime`: time-only ("12:44") with absolute tooltip on hover/focus.
 * - `TimeTooltip`: a time label with the absolute timestamp in a tooltip, shared by other drafts.
 */
import { Tooltip, TooltipContent, TooltipTrigger, cn, formatAbsoluteTime } from "@compozy/ui";

import { SWARM_NOW_MS } from "./fixtures/time";
import { formatClockOnly, formatPinnedElapsed, formatPinnedRelative } from "./swarm-time-format";

const TIME_TRIGGER_CLASS =
  "cursor-default rounded-xxs font-sans tabular-nums outline-none focus-visible:shadow-focus-ring";

/**
 * Time label with the absolute timestamp in a tooltip. A focusable label is a real button so
 * keyboard users reach the tooltip; inside buttons and interactive rows it stays a plain `<time>`.
 */
export function TimeTooltip({
  iso,
  text,
  focusable = true,
  className,
}: {
  iso: string;
  text: string;
  focusable?: boolean;
  className?: string;
}) {
  return (
    <Tooltip>
      {focusable ? (
        <TooltipTrigger
          render={<button className={cn(TIME_TRIGGER_CLASS, className)} type="button" />}
        >
          <time data-slot="time" dateTime={iso}>
            {text}
          </time>
        </TooltipTrigger>
      ) : (
        <TooltipTrigger
          render={
            <time className={cn(TIME_TRIGGER_CLASS, className)} data-slot="time" dateTime={iso} />
          }
        >
          {text}
        </TooltipTrigger>
      )}
      <TooltipContent>{formatAbsoluteTime(iso)}</TooltipContent>
    </Tooltip>
  );
}

export interface PinnedElapsedProps {
  iso: string;
  /** Reference epoch in ms; defaults to `SWARM_NOW_MS`. */
  nowMs?: number;
  /** Optional end ISO timestamp (e.g. `swarm.finishedAt`) to freeze elapsed duration at finish. */
  endIso?: string;
  /** Optional leading word inside the `<time>` label. */
  prefix?: string;
  /** Set false inside buttons or interactive rows so focus is not nested. */
  focusable?: boolean;
  className?: string;
}

/** Compact elapsed label ("48m", "3h 14m") pinned to `SWARM_NOW_MS` with absolute tooltip. */
export function PinnedElapsed({
  iso,
  nowMs = SWARM_NOW_MS,
  endIso,
  prefix,
  focusable = true,
  className,
}: PinnedElapsedProps) {
  const parsedEnd = endIso ? Date.parse(endIso) : Number.NaN;
  const referenceMs = Number.isFinite(parsedEnd) ? parsedEnd : nowMs;
  const label = formatPinnedElapsed(iso, referenceMs);
  const text = prefix && label ? `${prefix} ${label}` : label;

  return <TimeTooltip className={className} focusable={focusable} iso={iso} text={text} />;
}

export interface PinnedRelativeProps {
  iso: string;
  /** Reference epoch in ms; defaults to `SWARM_NOW_MS`. */
  nowMs?: number;
  /** Optional leading phrase such as `"retired"` → `"retired 12 min ago"`. */
  prefix?: string;
  /** Set false inside buttons or interactive rows so focus is not nested. */
  focusable?: boolean;
  className?: string;
}

/** Relative time ("8 min ago", "retired 12 min ago") pinned to `SWARM_NOW_MS` with absolute tooltip. */
export function PinnedRelative({
  iso,
  nowMs = SWARM_NOW_MS,
  prefix,
  focusable = true,
  className,
}: PinnedRelativeProps) {
  const label = formatPinnedRelative(iso, nowMs);
  const text = prefix && label ? `${prefix} ${label}` : label;

  return <TimeTooltip className={className} focusable={focusable} iso={iso} text={text} />;
}

/** Time-only ("12:44") with absolute timestamp on hover and focus. */
export function FeedClockTime({ iso, className }: { iso: string; className?: string }) {
  return <TimeTooltip className={className} iso={iso} text={formatClockOnly(iso)} />;
}

export interface AttentionRelativeTimeProps {
  iso: string;
  nowMs?: number;
  className?: string;
  focusable?: boolean;
}

/** Relative time ("12 min ago") pinned to `SWARM_NOW_MS` with absolute timestamp on hover and focus. */
export function AttentionRelativeTime({
  iso,
  nowMs = SWARM_NOW_MS,
  className,
  focusable = true,
}: AttentionRelativeTimeProps) {
  return <PinnedRelative className={className} focusable={focusable} iso={iso} nowMs={nowMs} />;
}
