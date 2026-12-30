import type { ProviderUsageLimit, ProviderUsagePeriod } from "./limits";

const HOUR_MS = 3_600_000;
const DAY_MS = 24 * HOUR_MS;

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

/** The windows of one limit on this axis, cut at its ends. None without a known reset. */
export function resetWindowsOnAxis(
  axis: ProviderUsageResetAxis,
  limit: Pick<ProviderUsageLimit, "resetsAt" | "durationMs">,
  now: number
): ProviderUsageResetWindow[] {
  if (limit.resetsAt === null) return [];
  const length = Math.max(limit.durationMs ?? axis.periodMs, HOUR_MS);
  const windows: ProviderUsageResetWindow[] = [];
  const first = Math.floor((axis.start - limit.resetsAt) / length);
  for (let end = limit.resetsAt + (first + 1) * length; end - length < axis.end; end += length) {
    const start = end - length;
    if (end <= axis.start) continue;
    windows.push({
      start: Math.max(start, axis.start),
      end: Math.min(end, axis.end),
      phase: end <= now ? "past" : start <= now ? "current" : "next",
    });
  }
  return windows;
}
