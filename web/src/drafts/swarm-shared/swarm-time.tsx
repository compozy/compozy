/**
 * Pinned-clock time display helpers built around `SWARM_NOW_MS` and `@compozy/ui`
 * `formatAbsoluteTime` (zero `Date.now()` reads so gallery labels never drift).
 *
 * Exports:
 * - `PinnedElapsed`: compact elapsed duration ("48m", "3h 14m") with absolute tooltip on hover/focus.
 * - `PinnedRelative`: relative age ("8 min ago", "retired 12 min ago" via `prefix`) with absolute tooltip.
 * - `AttentionRelativeTime`: attention-queue wrapper around `PinnedRelative`.
 * - `FeedClockTime`: time-only ("12:44") with absolute tooltip on hover/focus.
 * - `formatPinnedElapsed`, `formatPinnedRelative`, `formatShortDate`, `alignIsoToWallClock`,
 *   `dayKeyForIso`, `dayDividerLabel`.
 */
import { Tooltip, TooltipContent, TooltipTrigger, cn, formatAbsoluteTime } from "@compozy/ui";

import { SWARM_NOW_ISO, SWARM_NOW_MS } from "./fixtures/time";

const CLOCK_FORMATTER = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

const MONTH_DAY_FORMATTER = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
});

function formatClockOnly(iso: string): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  return CLOCK_FORMATTER.format(new Date(ms));
}

/** Compact pinned elapsed duration ("35s", "48m", "3h 14m", "2d 4h") against `nowMs`. */
export function formatPinnedElapsed(iso: string, nowMs = SWARM_NOW_MS): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const diffSec = Math.max(0, Math.round((nowMs - ms) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  const totalMins = Math.floor(diffSec / 60);
  if (totalMins < 60) return `${totalMins}m`;
  const totalHours = Math.floor(totalMins / 60);
  const mins = totalMins % 60;
  if (totalHours < 24) return mins > 0 ? `${totalHours}h ${mins}m` : `${totalHours}h`;
  const days = Math.floor(totalHours / 24);
  const hours = totalHours % 24;
  return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
}

/** Pinned relative age ("just now", "8 min ago", "2 hr ago", "3 days ago") against `nowMs`. */
export function formatPinnedRelative(iso: string, nowMs = SWARM_NOW_MS): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const diffSec = Math.max(0, Math.round((nowMs - ms) / 1000));
  if (diffSec < 60) return "just now";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins} min ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours} hr ago`;
  const days = Math.floor(hours / 24);
  return days === 1 ? "1 day ago" : `${days} days ago`;
}

/** Short calendar date ("Dec 3", "Dec 7") with no year or clock. */
export function formatShortDate(iso: string): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  return MONTH_DAY_FORMATTER.format(new Date(ms));
}

/**
 * Projects a fixture timestamp anchored to `referenceMs` (default `SWARM_NOW_MS`) onto
 * `wallNowMs` so read-only production views (`SessionListRowView`) that compare against
 * `Date.now()` print the exact pinned compact age without drifting across days.
 */
export function alignIsoToWallClock(
  pinnedIso: string,
  wallNowMs: number,
  referenceMs = SWARM_NOW_MS
): string {
  const ms = Date.parse(pinnedIso);
  if (!Number.isFinite(ms)) return pinnedIso;
  const elapsedMs = Math.max(0, referenceMs - ms);
  return new Date(wallNowMs - elapsedMs).toISOString();
}

/** Local calendar day key (`YYYY-MM-DD`) so day dividers match the browser's clock display. */
export function dayKeyForIso(iso: string): string {
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, "0");
  const d = String(date.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

/** Quiet label for day divider rows ("Today", "Yesterday", or "Dec 7") relative to `SWARM_NOW_ISO`. */
export function dayDividerLabel(iso: string): string {
  const target = new Date(iso);
  const base = new Date(SWARM_NOW_ISO);
  if (!Number.isFinite(target.getTime())) return "";
  const targetMidnight = new Date(target.getFullYear(), target.getMonth(), target.getDate()).getTime();
  const baseMidnight = new Date(base.getFullYear(), base.getMonth(), base.getDate()).getTime();
  const diffDays = Math.round((baseMidnight - targetMidnight) / 86_400_000);
  if (diffDays === 0) return "Today";
  if (diffDays === 1) return "Yesterday";
  return MONTH_DAY_FORMATTER.format(target);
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

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            className={cn(
              "cursor-default rounded-xxs font-sans tabular-nums outline-none focus-visible:shadow-focus-ring",
              className
            )}
            data-slot="time"
            dateTime={iso}
            tabIndex={focusable ? 0 : undefined}
          />
        }
      >
        {text}
      </TooltipTrigger>
      <TooltipContent>{formatAbsoluteTime(iso)}</TooltipContent>
    </Tooltip>
  );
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

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            className={cn(
              "cursor-default rounded-xxs font-sans tabular-nums outline-none focus-visible:shadow-focus-ring",
              className
            )}
            data-slot="time"
            dateTime={iso}
            tabIndex={focusable ? 0 : undefined}
          />
        }
      >
        {text}
      </TooltipTrigger>
      <TooltipContent>{formatAbsoluteTime(iso)}</TooltipContent>
    </Tooltip>
  );
}

/** Time-only ("12:44") with absolute timestamp on hover and focus. */
export function FeedClockTime({ iso, className }: { iso: string; className?: string }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <time
            className={cn(
              "cursor-default rounded-xxs font-sans tabular-nums outline-none focus-visible:shadow-focus-ring",
              className
            )}
            data-slot="time"
            dateTime={iso}
            tabIndex={0}
          />
        }
      >
        {formatClockOnly(iso)}
      </TooltipTrigger>
      <TooltipContent>{formatAbsoluteTime(iso)}</TooltipContent>
    </Tooltip>
  );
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
