/**
 * Pure timeline axis and idle-break math ported from Worqio
 * `modules/span-waterfall-axis.ts` and `modules/clock-lanes-model.ts`.
 * Collapses long stretches where no lane has activity into a fixed `BREAK_PX` gap.
 */
import { formatClockMs } from "./catalog-time";
import type { CatalogTimelineSpan } from "./catalog-types";

export const BREAK_PX = 20;
export const BREAK_SHARE = 0.22;
export const BREAK_MIN_MS = 30_000;

export interface TimelineAxisBreak {
  start: number;
  end: number;
}

export interface TimelineAxisPoint {
  frac: number;
  breaks: number;
}

export interface TimelineTick {
  id: string;
  at: number;
  label: string;
  point: TimelineAxisPoint;
}

export function computeAxisBreaks(
  spans: readonly CatalogTimelineSpan[],
  rangeFromMs: number,
  rangeToMs: number,
  cursorMs: number
): TimelineAxisBreak[] {
  const covered: (readonly [number, number])[] = [];
  for (const span of spans) {
    const start = Math.max(rangeFromMs, Date.parse(span.from));
    const end = Math.min(rangeToMs, Date.parse(span.to));
    if (end >= start) covered.push([start, end]);
  }
  covered.sort((a, b) => a[0] - b[0]);

  const idle: TimelineAxisBreak[] = [];
  let cursor = rangeFromMs;
  for (const [start, end] of covered) {
    if (start > cursor) {
      if (cursorMs > cursor && cursorMs < start) {
        idle.push({ start: cursor, end: cursorMs }, { start: cursorMs, end: start });
      } else {
        idle.push({ start: cursor, end: start });
      }
    }
    cursor = Math.max(cursor, end);
  }

  const lengths = covered.map(([start, end]) => end - start).sort((a, b) => a - b);
  const median = lengths[Math.floor(lengths.length / 2)] ?? 0;
  const least = Math.max(BREAK_MIN_MS, 2 * median);

  const breaks: TimelineAxisBreak[] = [];
  let visible = rangeToMs - rangeFromMs;
  const byLength = [...idle].sort((a, b) => b.end - b.start - (a.end - a.start));
  for (const gap of byLength) {
    const length = gap.end - gap.start;
    if (length <= visible * BREAK_SHARE || length < least) break;
    breaks.push(gap);
    visible -= length;
  }
  return breaks.sort((a, b) => a.start - b.start);
}

export function placeOnAxis(
  t: number,
  rangeFromMs: number,
  rangeToMs: number,
  breaks: readonly TimelineAxisBreak[]
): TimelineAxisPoint {
  const hidden = breaks.reduce((sum, item) => sum + (item.end - item.start), 0);
  const visible = Math.max(1, rangeToMs - rangeFromMs - hidden);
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
  const frac = Math.min(1, Math.max(0, (t - rangeFromMs - before) / visible));
  return { frac, breaks: count };
}

export function axisCssAt(point: TimelineAxisPoint, totalBreaks: number): string {
  if (totalBreaks === 0) return `${(point.frac * 100).toFixed(3)}%`;
  return `calc(${point.frac.toFixed(5)} * (100% - ${totalBreaks * BREAK_PX}px) + ${point.breaks * BREAK_PX}px)`;
}

export function axisCssBetween(
  a: TimelineAxisPoint,
  b: TimelineAxisPoint,
  totalBreaks: number
): string {
  const deltaFrac = Math.max(0, b.frac - a.frac);
  const deltaBreaks = Math.max(0, b.breaks - a.breaks);
  if (totalBreaks === 0) return `${Math.max(1.2, deltaFrac * 100).toFixed(3)}%`;
  return `max(6px, calc(${deltaFrac.toFixed(5)} * (100% - ${totalBreaks * BREAK_PX}px) + ${deltaBreaks * BREAK_PX}px))`;
}

export function formatAxisTime(ms: number): string {
  return formatClockMs(ms);
}

export function buildAxisTicks(
  rangeFromMs: number,
  rangeToMs: number,
  breaks: readonly TimelineAxisBreak[],
  count = 5
): TimelineTick[] {
  const safeCount = Math.max(2, count);
  const ticks: TimelineTick[] = [];
  for (let i = 0; i < safeCount; i += 1) {
    const ratio = i / (safeCount - 1);
    const at = Math.round(rangeFromMs + (rangeToMs - rangeFromMs) * ratio);
    const insideBreak = breaks.some(b => at > b.start && at < b.end);
    if (insideBreak) continue;
    ticks.push({
      id: `tick-${at}`,
      at,
      label: formatAxisTime(at),
      point: placeOnAxis(at, rangeFromMs, rangeToMs, breaks),
    });
  }
  return ticks;
}

export function formatBreakDuration(ms: number): string {
  const mins = Math.max(1, Math.round(ms / 60_000));
  if (mins < 60) return `${mins}m idle`;
  const hours = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? `${hours}h ${rem}m idle` : `${hours}h idle`;
}
