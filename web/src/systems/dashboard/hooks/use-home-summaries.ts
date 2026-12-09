import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";

import type { HomeScope } from "../lib/home-scope";
import {
  homeOutcomesWindowStart,
  homeTodayStart,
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

/**
 * Reads `GET /api/loop-executions/summary` (14-day outcomes + today's Loop steps)
 * and `GET /api/sessions/finished-summary` (today's finished sessions) within the
 * active workspace and profile scope.
 */
export function useHomeSummaries(
  scope: HomeScope,
  enabled: boolean,
  overviewToday?: HomeOverview["today"]
): HomeSummariesModel {
  const { params: profileScope } = useProfileReadScope();
  const [now] = useState(() => new Date());
  const outcomesSince = homeOutcomesWindowStart(now);
  const todaySince = homeTodayStart(now);

  const loopSummaryQuery = useQuery(
    homeLoopExecutionsSummaryOptions(
      { scope: scope.summaryScope, endedSince: outcomesSince, profileScope },
      enabled
    )
  );
  const finishedSessionsQuery = useQuery(
    homeFinishedSessionsSummaryOptions(
      { scope: scope.summaryScope, endedSince: todaySince, profileScope },
      enabled
    )
  );

  const outcomesStatus: HomeSurfaceStatus =
    loopSummaryQuery.data !== undefined
      ? "ready"
      : loopSummaryQuery.isError
        ? "error"
        : loopSummaryQuery.isLoading || !enabled
          ? "loading"
          : "ready";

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
