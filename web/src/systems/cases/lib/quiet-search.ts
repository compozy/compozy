/** What the address of the quiet heartbeats screen carries: the period and the filters of the read. */
import { QUIET_REASONS, type QuietReason } from "../types";

export type QuietPeriod = "today" | "24h" | "7d";
export const DEFAULT_QUIET_PERIOD: QuietPeriod = "today";

export interface QuietSearch {
  period?: QuietPeriod;
  instance?: string;
  reason?: QuietReason;
}

const PERIODS: readonly QuietPeriod[] = ["today", "24h", "7d"];
const HOUR_MS = 3_600_000;

export function validateQuietSearch(search: Record<string, unknown>): QuietSearch {
  const result: QuietSearch = {};
  const period = PERIODS.find(item => item === search.period);
  if (period && period !== DEFAULT_QUIET_PERIOD) result.period = period;
  const instance = typeof search.instance === "string" ? search.instance.trim() : "";
  if (instance) result.instance = instance;
  const reason = QUIET_REASONS.find(item => item === search.reason);
  if (reason) result.reason = reason;
  return result;
}

/** The start of the day in the reader's time zone. */
export function startOfDay(now: number): string {
  const date = new Date(now);
  date.setHours(0, 0, 0, 0);
  return date.toISOString();
}

export function quietSince(period: QuietPeriod, now: number): string {
  if (period === "today") return startOfDay(now);
  const start = now - (period === "24h" ? 24 : 7 * 24) * HOUR_MS;
  return new Date(Math.floor(start / 60_000) * 60_000).toISOString();
}

/**
 * The exclusive end that reads back exactly the rows a count promised: just after its newest one, so
 * a heartbeat recorded since then does not join the list.
 */
export const untilAfter = (lastAt: string) => new Date(Date.parse(lastAt) + 1).toISOString();
