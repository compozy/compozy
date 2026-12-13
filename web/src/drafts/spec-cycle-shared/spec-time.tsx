import { TimeTooltip } from "../swarm-shared/swarm-time";
import { SPEC_CYCLE_NOW_MS, formatPinnedElapsed, formatPinnedRelative } from "./fixtures/time";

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
