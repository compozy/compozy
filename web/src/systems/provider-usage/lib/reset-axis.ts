import type { ProviderUsageLimit, ProviderUsagePeriod } from "./limits";

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;
/** How far the clocks of the provider and of this page, which ticks, can be apart. */
const CLOCK_DRIFT_MS = 120_000;

/** The two periods of the reset windows: when they start, end, and what to print below them. */
export interface ProviderUsageResetAxis {
  start: number;
  end: number;
  periodMs: number;
  ticks: number[];
}

/** Midnight `days` after the day of `at`, in the operator's time zone. */
function dayAt(at: number, days: number): number {
  const date = new Date(at);
  date.setHours(0, 0, 0, 0);
  date.setDate(date.getDate() + days);
  return date.getTime();
}

/** Two periods, with now near the start of page 0; each page moves the axis by one period. */
export function buildResetAxis(
  period: ProviderUsagePeriod,
  page: number,
  now: number
): ProviderUsageResetAxis {
  if (period === "week") {
    const first = page * 7 - 1;
    return {
      start: dayAt(now, first),
      end: dayAt(now, first + 14),
      periodMs: 7 * DAY_MS,
      ticks: [0, 4, 8, 12].map(days => dayAt(now, first + days)),
    };
  }
  const start = Math.floor((now - HOUR_MS) / HOUR_MS) * HOUR_MS + page * 5 * HOUR_MS;
  return {
    start,
    end: start + 10 * HOUR_MS,
    periodMs: 5 * HOUR_MS,
    ticks: [0, 2, 4, 6, 8, 10].map(hours => start + hours * HOUR_MS),
  };
}

/** Where a time falls on the axis, in percent; outside 0–100 it is not on this page. */
export function axisShare(axis: ProviderUsageResetAxis, at: number): number {
  return ((at - axis.start) / (axis.end - axis.start)) * 100;
}

export type ProviderUsageWindowPhase = "past" | "current" | "next";

export interface ProviderUsageResetWindow {
  start: number;
  end: number;
  phase: ProviderUsageWindowPhase;
}

/** More windows than this on one axis are too narrow to tell apart. */
const MAX_DRAWN_WINDOWS = 60;

/**
 * The windows of one limit on this axis, cut at its ends. None without a known reset. When they are
 * too many to draw, the past and the next ones join into one span each; the current one keeps its
 * own reset times.
 */
export function resetWindowsOnAxis(
  axis: ProviderUsageResetAxis,
  limit: Pick<ProviderUsageLimit, "resetsAt" | "durationMs">,
  now: number
): ProviderUsageResetWindow[] {
  const { resetsAt, durationMs } = limit;
  if (resetsAt === null) return [];
  const length = durationMs !== null && durationMs > 0 ? durationMs : axis.periodMs;
  /** The end of the window that holds a time; a window does not hold its own end. */
  const endAfter = (at: number) => resetsAt + (Math.floor((at - resetsAt) / length) + 1) * length;
  const nearestEnd = endAfter(now);
  // A window that starts now can end a little later than one full length from this clock. Its
  // reported reset is still the end of the window in use.
  const drift = Math.min(CLOCK_DRIFT_MS, length / 100);
  const startsNow = resetsAt - nearestEnd === length && nearestEnd - now <= drift;
  const currentEnd = startsNow ? resetsAt : nearestEnd;
  const currentStart = currentEnd - length;
  const spans: Array<[start: number, end: number]> = [];
  if ((axis.end - axis.start) / length > MAX_DRAWN_WINDOWS) {
    spans.push([axis.start, currentStart], [currentStart, currentEnd], [currentEnd, axis.end]);
  } else {
    for (let end = endAfter(axis.start); end - length < axis.end; end += length) {
      spans.push([end - length, end]);
    }
  }
  return spans.flatMap(([from, to]) => {
    const start = Math.max(from, axis.start);
    const end = Math.min(to, axis.end);
    if (end <= start) return [];
    const phase: ProviderUsageWindowPhase =
      to <= currentStart ? "past" : from < currentEnd ? "current" : "next";
    return [{ start, end, phase }];
  });
}
