import { computeNextCronRuns } from "@compozy/ui/lib/schedule-cron-runs";

import { isValidCron } from "./cron-engine-parsing";

/**
 * Compute the upcoming fire times in the zone of the schedule, as the daemon does. An
 * unknown zone is UTC, as in the schedule sentence. Returns `null` for an invalid expression.
 */
export function cronNext(
  expr: string,
  count: number,
  now: number,
  timeZone: string | undefined
): Date[] | null {
  if (!isValidCron(expr)) return null;
  return computeNextCronRuns(expr, { count, now: new Date(now), timeZone: timeZone ?? "UTC" });
}
