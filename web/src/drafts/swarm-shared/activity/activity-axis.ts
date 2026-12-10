/**
 * Time-axis and idle-break math for the Activity lane chart (S10).
 * Ported from Worqio `modules/span-waterfall-axis.ts` and `modules/clock-lanes-model.ts`,
 * adapted for minute-scale swarm activity windows with zero `Date.now()` reads.
 */

/** Width of a collapsed idle stretch of the axis, in px. */
export const BREAK_PX = 20;

/** An uncovered idle stretch longer than this share of visible time collapses. */
export const BREAK_SHARE = 0.25;

/** Stretches shorter than this never collapse. */
export const BREAK_MIN_MS = 1_000;

export interface AxisBreak {
  start: number;
  end: number;
}

export interface AxisInterval {
  start: number;
  end: number;
}

export interface AxisPoint {
  /** Share of the visible (unbroken) time before the point, in `[0, 1]`. */
  frac: number;
  /** Number of collapsed breaks strictly before the point. */
  breaks: number;
}

export interface AxisScale {
  breaks: readonly AxisBreak[];
  range: readonly [number, number];
  /** CSS `left` length of a timestamp inside a track. */
  left: (t: number) => string;
  /** CSS `width` length between two timestamps inside a track. */
  width: (from: number, to: number) => string;
  /** Pixel X coordinate inside a track of width `trackPx` (for SVG mention curves). */
  xPx: (t: number, trackPx: number) => number;
  /** Share of visible (unbroken) time before a timestamp. */
  frac: (t: number) => number;
  /** Whether the timestamp falls inside the window. */
  within: (t: number) => boolean;
}

function splitAt(item: AxisBreak, t: number): AxisBreak[] {
  return t > item.start && t < item.end
    ? [
        { start: item.start, end: t },
        { start: t, end: item.end },
      ]
    : [item];
}

/**
 * Finds uncovered stretches across all active spans that exceed `BREAK_SHARE` of remaining
 * visible time and exceed `Math.max(BREAK_MIN_MS, medianFactor * medianSpan)`.
 * `playhead` is never inside a collapsed break: a stretch holding it splits there.
 *
 * `medianFactor` defaults to `2` (adapted from `10` in millisecond trace waterfalls so
 * multi-hour swarm runs collapse hour-long idle periods between 10–20 minute turns).
 */
export function axisBreaks(
  activeSpans: readonly AxisInterval[],
  range: readonly [number, number],
  playhead: number,
  medianFactor = 2
): AxisBreak[] {
  const [from, to] = range;
  if (to <= from) return [];

  const covered: (readonly [number, number])[] = [];
  for (const span of activeSpans) {
    const start = Math.max(from, span.start);
    const end = Math.min(to, span.end);
    if (end > start) covered.push([start, end]);
  }
  if (covered.length === 0) return [];

  covered.sort((a, b) => a[0] - b[0]);
  const idle: AxisBreak[] = [];
  let cursor = from;
  for (const [start, end] of covered) {
    if (start > cursor) {
      idle.push(...splitAt({ start: cursor, end: start }, playhead));
    }
    cursor = Math.max(cursor, end);
  }

  const lengths = covered.map(([start, end]) => end - start).sort((a, b) => a - b);
  const median = lengths[Math.floor(lengths.length / 2)] ?? 0;
  const least = Math.max(BREAK_MIN_MS, medianFactor * median);

  const breaks: AxisBreak[] = [];
  let visible = to - from;
  for (const item of idle.sort((a, b) => b.end - b.start - (a.end - a.start))) {
    const length = item.end - item.start;
    if (length <= visible * BREAK_SHARE || length < least) break;
    breaks.push(item);
    visible -= length;
  }

  return breaks.sort((a, b) => a.start - b.start);
}

/** Projects a timestamp onto the axis; times inside a collapsed break pin to its start. */
export function place(
  t: number,
  range: readonly [number, number],
  breaks: readonly AxisBreak[]
): AxisPoint {
  const [from, to] = range;
  const hidden = breaks.reduce((sum, item) => sum + (item.end - item.start), 0);
  const visible = Math.max(1, to - from - hidden);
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
  const frac = Math.min(1, Math.max(0, (t - from - before) / visible));
  return { frac, breaks: count };
}

/** CSS `left` position of an axis point inside a track with `total` breaks. */
export function cssAt(point: AxisPoint, total: number): string {
  if (total === 0) return `${(point.frac * 100).toFixed(4)}%`;
  return `calc(${point.frac} * (100% - ${total * BREAK_PX}px) + ${point.breaks * BREAK_PX}px)`;
}

/** CSS `width` between two axis points inside a track with `total` breaks. */
export function cssBetween(a: AxisPoint, b: AxisPoint, total: number): string {
  if (total === 0) return `${Math.max(0, (b.frac - a.frac) * 100).toFixed(4)}%`;
  return `calc(${Math.max(0, b.frac - a.frac)} * (100% - ${total * BREAK_PX}px) + ${Math.max(0, b.breaks - a.breaks) * BREAK_PX}px)`;
}

/** Pixel X position inside a track of width `trackPx`, matching `cssAt` exactly. */
export function pointToPx(point: AxisPoint, total: number, trackPx: number): number {
  const usable = Math.max(0, trackPx - total * BREAK_PX);
  return point.frac * usable + point.breaks * BREAK_PX;
}

const SECOND = 1_000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;

const STEPS = [
  15 * SECOND,
  30 * SECOND,
  MINUTE,
  2 * MINUTE,
  5 * MINUTE,
  10 * MINUTE,
  15 * MINUTE,
  20 * MINUTE,
  30 * MINUTE,
  HOUR,
  2 * HOUR,
  3 * HOUR,
  6 * HOUR,
  12 * HOUR,
  24 * HOUR,
] as const;

/** Smallest round step that splits `visibleMs` into at most `maxIntervals` intervals. */
export function niceStep(visibleMs: number, maxIntervals = 5): number {
  return STEPS.find(step => visibleMs / step <= maxIntervals) ?? 24 * HOUR;
}

/**
 * Duration ticks at round offsets from window start, skipping any tick inside a break.
 * Step derives from visible (unbroken) time so collapsed idle stretches never thin out ticks.
 */
export function durationTicks(
  range: readonly [number, number],
  breaks: readonly AxisBreak[],
  maxIntervals = 5
): number[] {
  const [from, to] = range;
  const hidden = breaks.reduce((sum, item) => sum + (item.end - item.start), 0);
  const step = niceStep(Math.max(1, to - from - hidden), maxIntervals);
  const ticks: number[] = [];
  for (let offset = 0; from + offset <= to; offset += step) {
    const t = from + offset;
    if (!breaks.some(item => t > item.start && t < item.end)) ticks.push(t);
  }
  return ticks;
}

/** Shared scale used by axis ticks, vertical guides, lane spans, break bands, and SVG curves. */
export function axisScale(
  range: readonly [number, number],
  breaks: readonly AxisBreak[]
): AxisScale {
  const total = breaks.length;
  const at = (t: number) => place(t, range, breaks);
  return {
    breaks,
    range,
    left: t => cssAt(at(t), total),
    width: (from, to) => cssBetween(at(from), at(to), total),
    xPx: (t, trackPx) => pointToPx(at(t), total, trackPx),
    frac: t => at(t).frac,
    within: t => t >= range[0] && t <= range[1],
  };
}

/** Drops ticks too close to the previous kept tick or to a break boundary. */
export function thinTicks(ticks: readonly number[], scale: AxisScale, gap = 0.16): number[] {
  const marks = scale.breaks.flatMap(item => [scale.frac(item.start), scale.frac(item.end)]);
  const kept: number[] = [];
  for (const t of ticks) {
    const at = scale.frac(t);
    const last = kept.at(-1);
    const crowded = last !== undefined && at - scale.frac(last) < gap;
    const nearEnd = at > 0.9;
    const nearBreak = kept.length > 0 && marks.some(mark => Math.abs(at - mark) < gap * 0.85);
    if (!crowded && !nearBreak && !nearEnd) kept.push(t);
  }
  return kept;
}

/** Determines which breaks have horizontal room for their "+42m" chip. */
export function labeledBreaks(scale: AxisScale, trackPx = 300, chipPx = 56): Set<number> {
  const safeTrack = Math.max(120, trackPx);
  const unit = BREAK_PX / safeTrack;
  const total = scale.breaks.length;
  const kept = new Set<number>();
  let lastCenter: number | null = null;

  scale.breaks.forEach((item, index) => {
    const center = scale.frac(item.start) * (1 - total * unit) + (index + 0.5) * unit;
    const fitsStart = center - (chipPx / 2 + 8) / safeTrack >= 0;
    const fitsPrev = lastCenter === null || center - lastCenter >= chipPx / safeTrack;
    if (fitsStart && fitsPrev) {
      kept.add(item.start);
      lastCenter = center;
    }
  });
  return kept;
}

/** Formats a duration in ms as plain compact copy (e.g. `45s`, `14m`, `1h 32m`). */
export function formatSpanDuration(durationMs: number): string {
  const totalSec = Math.max(0, Math.round(durationMs / 1_000));
  if (totalSec < 60) return `${totalSec}s`;
  const totalMin = Math.round(totalSec / 60);
  if (totalMin < 60) return `${totalMin}m`;
  const hours = Math.floor(totalMin / 60);
  const remMin = totalMin % 60;
  return remMin > 0 ? `${hours}h ${remMin}m` : `${hours}h`;
}

/** Formats a tick label relative to the end of the window (e.g. `-48m`, `-1h 30m`). */
export function formatAxisOffset(tickMs: number, endMs: number): string {
  const diff = Math.max(0, endMs - tickMs);
  if (diff < 30_000) return "now";
  return `-${formatSpanDuration(diff)}`;
}

export interface HorizontalBox {
  minX: number;
  maxX: number;
}

/** Estimates the horizontal pixel box of an axis label or cursor pill for collision hiding. */
export function axisLabelBox(
  x: number,
  text: string,
  align: "left" | "center" | "right",
  padPx = 4
): HorizontalBox {
  const width = Math.max(20, Math.ceil(text.length * 5.6 + padPx));
  if (align === "left") return { minX: x, maxX: x + width };
  if (align === "right") return { minX: x - width, maxX: x };
  return { minX: x - width / 2, maxX: x + width / 2 };
}

/** True when two horizontal label boxes collide within `gapPx` breathing room. */
export function boxesOverlap(a: HorizontalBox, b: HorizontalBox, gapPx = 3): boolean {
  return a.maxX + gapPx > b.minX && a.minX - gapPx < b.maxX;
}

/** Text of the playhead tag: `now` while live, `start` at the origin, otherwise the offset. */
export function playheadTagFor(
  clockState: "live" | "replay" | "paused",
  playheadMs: number,
  fromMs: number,
  toMs: number
): string {
  if (clockState === "live") return "now";
  if (playheadMs <= fromMs + 1) return "start";
  return formatAxisOffset(playheadMs, toMs);
}
