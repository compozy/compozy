import * as m from "@compozy/i18n/messages/ui_content";
import { localeFormatter } from "../../lib/locale-formatter";
import { getLocale } from "@compozy/i18n";
/**
 * Time axis math for `LaneChart`. Long stretches where no lane has activity collapse into a
 * fixed `LANE_AXIS_BREAK_PX` gap, so short bursts stay readable on a long range.
 */
export const LANE_AXIS_BREAK_PX = 20;
const BREAK_SHARE = 0.22;
const BREAK_MIN_MS = 30_000;

export interface LaneAxisBreak {
  start: number;
  end: number;
}

/** A position on the axis: the fraction of the visible (uncollapsed) time, and the breaks before it. */
export interface LaneAxisPoint {
  frac: number;
  breaks: number;
}

export interface LaneAxisTick {
  id: string;
  at: number;
  label: string;
  point: LaneAxisPoint;
}

interface Interval {
  from: number;
  to: number;
}

function idleGaps(covered: readonly Interval[], fromMs: number, cursorMs: number): LaneAxisBreak[] {
  const idle: LaneAxisBreak[] = [];
  let cursor = fromMs;
  for (const { from, to } of covered) {
    if (from > cursor) {
      // A gap that holds the playhead splits there, so the playhead never sits inside a break.
      if (cursorMs > cursor && cursorMs < from) {
        idle.push({ start: cursor, end: cursorMs }, { start: cursorMs, end: from });
      } else {
        idle.push({ start: cursor, end: from });
      }
    }
    cursor = Math.max(cursor, to);
  }
  return idle;
}

/**
 * Picks the idle gaps to collapse: the longest first, while each is longer than twice the median
 * activity (and at least 30 s) and longer than 22% of the still-visible time.
 */
export function computeLaneAxisBreaks(
  intervals: readonly Interval[],
  fromMs: number,
  toMs: number,
  cursorMs: number
): LaneAxisBreak[] {
  const covered: Interval[] = [];
  for (const item of intervals) {
    const from = Math.max(fromMs, item.from);
    const to = Math.min(toMs, item.to);
    if (to >= from) covered.push({ from, to });
  }
  covered.sort((a, b) => a.from - b.from);

  const lengths = covered.map(item => item.to - item.from).sort((a, b) => a - b);
  const median = lengths[Math.floor(lengths.length / 2)] ?? 0;
  const least = Math.max(BREAK_MIN_MS, 2 * median);

  const breaks: LaneAxisBreak[] = [];
  let visible = toMs - fromMs;
  const byLength = idleGaps(covered, fromMs, cursorMs).sort(
    (a, b) => b.end - b.start - (a.end - a.start)
  );
  for (const gap of byLength) {
    const length = gap.end - gap.start;
    if (length <= visible * BREAK_SHARE || length < least) break;
    breaks.push(gap);
    visible -= length;
  }
  return breaks.sort((a, b) => a.start - b.start);
}

export function placeOnLaneAxis(
  t: number,
  fromMs: number,
  toMs: number,
  breaks: readonly LaneAxisBreak[]
): LaneAxisPoint {
  const hidden = breaks.reduce((sum, item) => sum + (item.end - item.start), 0);
  const visible = Math.max(1, toMs - fromMs - hidden);
  let before = 0;
  let count = 0;
  for (const item of breaks) {
    if (t >= item.end) {
      before += item.end - item.start;
      count += 1;
    } else if (t > item.start) {
      before += t - item.start;
    }
  }
  return { frac: Math.min(1, Math.max(0, (t - fromMs - before) / visible)), breaks: count };
}

/** CSS `left` for a point, with each break taking a fixed pixel width. */
export function laneAxisCssAt(point: LaneAxisPoint, totalBreaks: number): string {
  if (totalBreaks === 0) return `${(point.frac * 100).toFixed(3)}%`;
  const fixed = totalBreaks * LANE_AXIS_BREAK_PX;
  return `calc(${point.frac.toFixed(5)} * (100% - ${fixed}px) + ${point.breaks * LANE_AXIS_BREAK_PX}px)`;
}

/** CSS `width` between two points, with a small minimum so a short span stays visible. */
export function laneAxisCssBetween(
  a: LaneAxisPoint,
  b: LaneAxisPoint,
  totalBreaks: number
): string {
  const deltaFrac = Math.max(0, b.frac - a.frac);
  const deltaBreaks = Math.max(0, b.breaks - a.breaks);
  if (totalBreaks === 0) return `${Math.max(1.2, deltaFrac * 100).toFixed(3)}%`;
  const fixed = totalBreaks * LANE_AXIS_BREAK_PX;
  return `max(6px, calc(${deltaFrac.toFixed(5)} * (100% - ${fixed}px) + ${deltaBreaks * LANE_AXIS_BREAK_PX}px))`;
}

const CLOCK_FORMATTER = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

/** Epoch milliseconds as a 24-hour clock (`16:19`). */
export function formatLaneClock(ms: number, locale = getLocale()): string {
  if (!Number.isFinite(ms)) return "";
  return CLOCK_FORMATTER(locale).format(new Date(ms));
}

/** Evenly spaced ticks, skipping any tick that falls inside a collapsed break. */
export function buildLaneAxisTicks(
  fromMs: number,
  toMs: number,
  breaks: readonly LaneAxisBreak[],
  count = 5,
  locale = getLocale()
): LaneAxisTick[] {
  const safeCount = Math.max(2, count);
  const ticks: LaneAxisTick[] = [];
  for (let i = 0; i < safeCount; i += 1) {
    const at = Math.round(fromMs + ((toMs - fromMs) * i) / (safeCount - 1));
    if (breaks.some(item => at > item.start && at < item.end)) continue;
    ticks.push({
      id: `tick-${at}`,
      at,
      label: formatLaneClock(at, locale),
      point: placeOnLaneAxis(at, fromMs, toMs, breaks),
    });
  }
  return ticks;
}

/** The ticks at least `gap` of the axis apart, always with the first and the last one. */
export function spacedLaneAxisTicks(
  ticks: readonly LaneAxisTick[],
  gap: number
): ReadonlySet<string> {
  const first = ticks[0];
  const last = ticks.at(-1);
  if (!first || !last) return new Set();
  const kept = new Set([first.id, last.id]);
  let previous = first.point.frac;
  for (const tick of ticks) {
    if (tick.point.frac - previous < gap || last.point.frac - tick.point.frac < gap) continue;
    kept.add(tick.id);
    previous = tick.point.frac;
  }
  return kept;
}

/** A collapsed gap as idle time (`12m idle`, `1h 5m idle`). */
export function formatLaneIdle(ms: number, locale = getLocale()): string {
  const mins = Math.max(1, Math.round(ms / 60_000));
  if (mins < 60) return m.ui_content_idle_minutes({ mins }, { locale });
  const hours = Math.floor(mins / 60);
  const rest = mins % 60;
  return rest > 0
    ? m.ui_content_idle_hours_minutes({ hours, rest }, { locale })
    : m.ui_content_idle_hours({ hours }, { locale });
}

/** A stretch of the axis that the caller folds, with its own words. */
export interface LaneChartFold {
  id: string;
  /** ISO 8601 bounds. */
  from: string;
  to: string;
  label: string;
  /** The records of the stretch are not complete: it is drawn open, not hatched. */
  uncertain?: boolean;
}

export interface PlacedLaneFold extends LaneAxisBreak {
  fold: LaneChartFold;
}

/** The folds inside the range, in time order. A fold never overlaps the one before it. */
export function placeLaneFolds(
  folds: readonly LaneChartFold[],
  fromMs: number,
  toMs: number
): PlacedLaneFold[] {
  const placed: PlacedLaneFold[] = [];
  const sorted = folds
    .map(fold => ({ fold, start: Date.parse(fold.from), end: Date.parse(fold.to) }))
    .sort((a, b) => a.start - b.start);
  let cursor = fromMs;
  for (const item of sorted) {
    const start = Math.max(cursor, item.start);
    const end = Math.min(toMs, item.end);
    if (!(end > start)) continue;
    placed.push({ fold: item.fold, start, end });
    cursor = end;
  }
  return placed;
}
