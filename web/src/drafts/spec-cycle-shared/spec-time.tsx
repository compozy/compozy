import { Tooltip, TooltipContent, TooltipTrigger, cn, formatAbsoluteTime } from "@compozy/ui";

import { SPEC_CYCLE_NOW_MS, formatPinnedElapsed, formatPinnedRelative } from "./fixtures/time";

const TIME_TRIGGER_CLASS =
  "cursor-default rounded-xxs font-sans tabular-nums outline-none focus-visible:shadow-focus-ring";

function TimeTooltip({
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
  nowMs?: number;
  endIso?: string;
  prefix?: string;
  focusable?: boolean;
  className?: string;
}

/** Compact elapsed label ("48m", "2h 18m") pinned to `SPEC_CYCLE_NOW_MS` with absolute tooltip. */
export function PinnedElapsed({
  iso,
  nowMs = SPEC_CYCLE_NOW_MS,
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
  nowMs?: number;
  prefix?: string;
  focusable?: boolean;
  className?: string;
}

/** Relative time ("6 min ago") pinned to `SPEC_CYCLE_NOW_MS` with absolute tooltip. */
export function PinnedRelative({
  iso,
  nowMs = SPEC_CYCLE_NOW_MS,
  prefix,
  focusable = true,
  className,
}: PinnedRelativeProps) {
  const label = formatPinnedRelative(iso, nowMs);
  const text = prefix && label ? `${prefix} ${label}` : label;

  return <TimeTooltip className={className} focusable={focusable} iso={iso} text={text} />;
}
