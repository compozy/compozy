import { getLocale } from "@compozy/i18n";
import type {
  HomeFinishedSessionsSummary,
  HomeFinishedTodayModel,
  HomeLoopExecutionsSummary,
  HomeOutcomesDay,
  HomeOutcomesModel,
  HomeOverview,
} from "../types";

export const HOME_OUTCOMES_WINDOW_DAYS = 14;

export function localDayKey(date: Date): string {
  const year = String(date.getFullYear()).padStart(4, "0");
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${year}-${month}-${day}`;
}

/**
 * Browser IANA timezone name (e.g. `"America/New_York"`), passed as `tz` so the daemon
 * buckets each calendar day with its own DST offset rather than reusing today's offset
 * across the entire 14-day window.
 */
export function localTimeZone(): string | undefined {
  try {
    const zone = Intl.DateTimeFormat(getLocale()).resolvedOptions().timeZone?.trim();
    return zone && zone !== "Local" ? zone : undefined;
  } catch {
    return undefined;
  }
}

/** Milliseconds until just past the next local midnight, for rolling day-scoped queries. */
export function msUntilNextLocalMidnight(now: Date = new Date()): number {
  const nextMidnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 0, 0, 0, 50);
  return Math.max(1_000, nextMidnight.getTime() - now.getTime());
}

/**
 * Start of the local 14-day outcomes window (`ended_since` for `GET /api/loop-executions/summary`).
 * Stable for the entire local calendar day so preload and mounted queries share one cache entry
 * and match the daemon's local calendar-day bucketing.
 */
export function homeOutcomesWindowStart(
  now: Date = new Date(),
  windowDays: number = HOME_OUTCOMES_WINDOW_DAYS
): string {
  const start = new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate() - (windowDays - 1),
    0,
    0,
    0,
    0
  );
  return start.toISOString();
}

/**
 * Start of the local calendar day (`ended_since` for `GET /api/sessions/finished-summary`).
 * Stable for the entire local calendar day so preload and mounted queries share one cache entry.
 */
export function homeTodayStart(now: Date = new Date()): string {
  return new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0, 0).toISOString();
}

/** Projects sparse local-day execution counts into a zero-filled 14-day Outcomes model. */
export function projectLoopExecutionOutcomes(
  summary: HomeLoopExecutionsSummary | undefined,
  now: Date = new Date(),
  windowDays: number = HOME_OUTCOMES_WINDOW_DAYS
): HomeOutcomesModel {
  const byDate = new Map((summary?.days ?? []).map(day => [day.date, day]));
  const days: HomeOutcomesDay[] = [];
  let finished = 0;
  let failed = 0;
  let canceled = 0;
  let replaced = 0;

  for (let offset = windowDays - 1; offset >= 0; offset -= 1) {
    const date = localDayKey(
      new Date(now.getFullYear(), now.getMonth(), now.getDate() - offset, 0, 0, 0, 0)
    );
    const match = byDate.get(date);
    const day: HomeOutcomesDay = {
      date,
      finished: match?.finished ?? 0,
      failed: match?.failed ?? 0,
      canceled: match?.canceled ?? 0,
      replaced: match?.replaced ?? 0,
    };
    finished += day.finished;
    failed += day.failed;
    canceled += day.canceled;
    replaced += day.replaced;
    days.push(day);
  }

  const total = finished + failed + canceled;
  return {
    windowDays,
    days,
    finished,
    failed,
    canceled,
    replaced,
    successPct: total > 0 ? (finished / total) * 100 : 0,
    hasData: total > 0,
  };
}

/** Fallback projection from `overview.outcomes` for standalone previews and stories. */
export function projectOverviewOutcomes(outcomes: HomeOverview["outcomes"]): HomeOutcomesModel {
  const days: HomeOutcomesDay[] = outcomes.days.map(day => ({
    date: day.date,
    finished: day.completed,
    failed: day.failed,
    canceled: day.canceled,
    replaced: 0,
  }));
  const total = outcomes.completed + outcomes.failed + outcomes.canceled;
  return {
    windowDays: outcomes.window_days,
    days,
    finished: outcomes.completed,
    failed: outcomes.failed,
    canceled: outcomes.canceled,
    replaced: 0,
    successPct: outcomes.success_pct,
    hasData: total > 0,
  };
}

/**
 * Combines today's normally-finished sessions (`GET /api/sessions/finished-summary`) and
 * today's finished Loop steps (`GET /api/loop-executions/summary`) using the same local
 * calendar-day boundary. Falls back cleanly when a summary read failed, flagging the
 * unavailable half instead of claiming zero.
 */
export function projectFinishedToday(input: {
  sessionsSummary?: HomeFinishedSessionsSummary;
  sessionsError?: boolean;
  sessionsLoading?: boolean;
  loopSummary?: HomeLoopExecutionsSummary;
  loopError?: boolean;
  loopLoading?: boolean;
  overviewToday?: HomeOverview["today"];
  now?: Date;
}): HomeFinishedTodayModel {
  const now = input.now ?? new Date();
  const todayKey = localDayKey(now);

  const sessionsKnown =
    !input.sessionsError &&
    (input.sessionsSummary !== undefined || input.overviewToday !== undefined);
  const sessions = input.sessionsError
    ? 0
    : input.sessionsSummary !== undefined
      ? (input.sessionsSummary.days.find(day => day.date === todayKey)?.finished ?? 0)
      : (input.overviewToday?.sessions_finished ?? 0);

  const loopsKnown =
    !input.loopError && (input.loopSummary !== undefined || input.overviewToday !== undefined);
  let loopSteps = 0;
  let failed = 0;
  if (!input.loopError) {
    if (input.loopSummary !== undefined) {
      const todayRow = input.loopSummary.days.find(day => day.date === todayKey);
      loopSteps = todayRow?.finished ?? 0;
      failed = todayRow?.failed ?? 0;
    } else if (input.overviewToday !== undefined) {
      loopSteps = input.overviewToday.runs_completed;
      failed = input.overviewToday.runs_failed;
    }
  }

  const loading = Boolean(
    (input.sessionsLoading && input.sessionsSummary === undefined) ||
    (input.loopLoading && input.loopSummary === undefined)
  );

  return {
    sessions,
    loopSteps,
    failed,
    sessionsKnown,
    loopsKnown,
    loading,
  };
}
