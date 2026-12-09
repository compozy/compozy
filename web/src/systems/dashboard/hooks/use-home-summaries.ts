import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import type { HomeScope } from "../lib/home-scope";
import {
  homeOutcomesWindowStart,
  homeTodayStart,
  localTzOffsetMinutes,
  msUntilNextLocalMidnight,
  projectFinishedToday,
  projectLoopExecutionOutcomes,
} from "../lib/home-summaries";
import {
  homeFinishedSessionsSummaryOptions,
  homeLoopExecutionsSummaryOptions,
} from "../lib/query-options";
import type {
  HomeFinishedTodayModel,
  HomeOutcomesModel,
  HomeOverview,
  HomeSurfaceStatus,
} from "../types";

export interface HomeSummariesModel {
  outcomes: HomeOutcomesModel;
  outcomesStatus: HomeSurfaceStatus;
  outcomesErrorMessage: string | null;
  finishedToday: HomeFinishedTodayModel;
}

function resolveOutcomesStatus(
  hasData: boolean,
  isError: boolean,
  isLoading: boolean,
  enabled: boolean
): HomeSurfaceStatus {
  if (hasData) return "ready";
  if (isError) return "error";
  return isLoading || !enabled ? "loading" : "ready";
}

/**
 * Reads `GET /api/loop-executions/summary` (14-day outcomes + today's Loop steps)
 * and `GET /api/sessions/finished-summary` (today's finished sessions) within the
 * active workspace and profile scope. Automatically rolls day-scoped filters and
 * query keys across local midnight.
 */
export function useHomeSummaries(
  scope: HomeScope,
  enabled: boolean,
  overviewToday?: HomeOverview["today"]
): HomeSummariesModel {
  const { params: profileScope } = useProfileReadScope();
  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const timer = window.setTimeout(() => setNow(new Date()), msUntilNextLocalMidnight(now));
    return () => window.clearTimeout(timer);
  }, [now]);

  const outcomesSince = homeOutcomesWindowStart(now);
  const todaySince = homeTodayStart(now);
  const tzOffsetMinutes = localTzOffsetMinutes(now);

  const loopSummaryQuery = useQuery(
    homeLoopExecutionsSummaryOptions(
      { scope: scope.summaryScope, endedSince: outcomesSince, tzOffsetMinutes, profileScope },
      enabled
    )
  );
  const finishedSessionsQuery = useQuery(
    homeFinishedSessionsSummaryOptions(
      { scope: scope.summaryScope, endedSince: todaySince, tzOffsetMinutes, profileScope },
      enabled
    )
  );

  const outcomesStatus = resolveOutcomesStatus(
    loopSummaryQuery.data !== undefined,
    loopSummaryQuery.isError,
    loopSummaryQuery.isLoading,
    enabled
  );

  const outcomes = projectLoopExecutionOutcomes(loopSummaryQuery.data, now);
  const finishedToday = projectFinishedToday({
    sessionsSummary: finishedSessionsQuery.data,
    sessionsError: finishedSessionsQuery.isError,
    sessionsLoading: finishedSessionsQuery.isLoading || !enabled,
    loopSummary: loopSummaryQuery.data,
    loopError: loopSummaryQuery.isError,
    loopLoading: loopSummaryQuery.isLoading || !enabled,
    overviewToday,
    now,
  });

  return {
    outcomes,
    outcomesStatus,
    outcomesErrorMessage:
      loopSummaryQuery.error instanceof Error ? loopSummaryQuery.error.message : null,
    finishedToday,
  };
}
