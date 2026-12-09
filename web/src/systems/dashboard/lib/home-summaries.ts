import type {
  HomeFinishedSessionsSummary,
  HomeFinishedTodayModel,
  HomeLoopExecutionsSummary,
  HomeOutcomesDay,
  HomeOutcomesModel,
  HomeOverview,
} from "../types";

export const HOME_OUTCOMES_WINDOW_DAYS = 14;

function utcDayKey(date: Date): string {
  return date.toISOString().slice(0, 10);
}

/**
 * Start of the UTC 14-day outcomes window (`ended_since` for `GET /api/loop-executions/summary`).
 * Stable for the entire UTC calendar day so preload and mounted queries share one cache entry.
 */
export function homeOutcomesWindowStart(
  now: Date = new Date(),
  windowDays: number = HOME_OUTCOMES_WINDOW_DAYS
): string {
  const start = new Date(
    Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - (windowDays - 1))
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

/** Projects sparse UTC daily execution counts into a zero-filled 14-day Outcomes model. */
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
    const date = utcDayKey(
      new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - offset))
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
 * today's finished Loop steps (`GET /api/loop-executions/summary`). Falls back cleanly when
 * a summary read failed, flagging the unavailable half instead of claiming zero.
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
  const todayUtc = utcDayKey(now);

  const sessionsKnown =
    !input.sessionsError &&
    (input.sessionsSummary !== undefined || input.overviewToday !== undefined);
  const sessions = input.sessionsError
    ? 0
    : input.sessionsSummary !== undefined
      ? input.sessionsSummary.days.reduce((sum, day) => sum + day.finished, 0)
      : (input.overviewToday?.sessions_finished ?? 0);

  const loopsKnown =
    !input.loopError && (input.loopSummary !== undefined || input.overviewToday !== undefined);
  let loopSteps = 0;
  let failed = 0;
  if (!input.loopError) {
    if (input.loopSummary !== undefined) {
      const todayRow = input.loopSummary.days.find(day => day.date === todayUtc);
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
