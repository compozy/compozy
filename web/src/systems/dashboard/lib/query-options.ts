import { queryOptions } from "@tanstack/react-query";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { LoopBreadthTarget } from "@/systems/workspace";

import { fetchPermissionEntries, fetchPermissionRollup } from "../adapters/activity-api";
import {
  getHomeFinishedSessionsSummary,
  getHomeLoopExecutionsSummary,
  listHomeAttentionLoopNodes,
  type HomeSummaryRequest,
} from "../adapters/home-summary-api";
import { getFirstTaskRun, listFirstTasks } from "../adapters/first-task-api";
import { getHomeActivity, getHomeOverview } from "../adapters/overview-api";
import type { FirstTaskScope, HomeActivityFilter, HomeOverviewFilter } from "../types";
import type { ActivityFilter } from "./activity-view";
import { NEEDS_YOU_LOOP_NODE_LIMIT } from "./home-working-now-query";
import { dashboardKeys } from "./query-keys";
import { OVERVIEW_REFETCH_INTERVAL } from "./query-policy";

export function permissionRollupOptions(
  filter: ActivityFilter,
  profile: ProfileScopeParams,
  tz?: string
) {
  return queryOptions({
    queryKey: dashboardKeys.permissionRollup(filter, profile, tz),
    queryFn: ({ signal }) => fetchPermissionRollup(filter, profile, tz, signal),
    staleTime: OVERVIEW_STALE_TIME,
    placeholderData: previous => previous,
  });
}

export function permissionEntriesOptions(
  filter: ActivityFilter,
  profile: ProfileScopeParams,
  tz?: string
) {
  return queryOptions({
    queryKey: dashboardKeys.permissionEntries(filter, profile, tz),
    queryFn: ({ signal }) => fetchPermissionEntries(filter, profile, tz, signal),
    staleTime: OVERVIEW_STALE_TIME,
    placeholderData: previous => previous,
  });
}

export const OVERVIEW_STALE_TIME = 15_000;
export const ACTIVITY_STALE_TIME = 5_000;
export const ATTENTION_NODES_STALE_TIME = 5_000;
export const ATTENTION_NODES_REFETCH_INTERVAL = 15_000;
export const HOME_ACTIVITY_LIMIT = 30;

/**
 * Placeholder rule for the overview: while another usage window loads, the last window's overview
 * stays on screen instead of blanking the whole page into its skeleton. Only the usage window may
 * differ: a new project, profile or lens shows nothing stale.
 */
export function keepOverviewAcrossUsageWindow<TData>(
  previousData: TData | undefined,
  previousKey: readonly unknown[] | undefined,
  nextKey: readonly unknown[]
): TData | undefined {
  if (!previousKey) return undefined;
  return JSON.stringify(dashboardKeys.overviewPopulation(previousKey)) ===
    JSON.stringify(dashboardKeys.overviewPopulation(nextKey))
    ? previousData
    : undefined;
}

export function homeOverviewOptions(filters: HomeOverviewFilter = {}, enabled = true) {
  const queryKey = dashboardKeys.overview(filters);
  return queryOptions({
    queryKey,
    queryFn: ({ signal }) => getHomeOverview(filters, signal),
    placeholderData: (previousData, previousQuery) =>
      keepOverviewAcrossUsageWindow(previousData, previousQuery?.queryKey, queryKey),
    staleTime: OVERVIEW_STALE_TIME,
    refetchInterval: OVERVIEW_REFETCH_INTERVAL,
    enabled,
  });
}

export function homeActivityOptions(filters: HomeActivityFilter = {}, enabled = true) {
  const withLimit: HomeActivityFilter = { limit: HOME_ACTIVITY_LIMIT, ...filters };
  return queryOptions({
    queryKey: dashboardKeys.activity(withLimit),
    queryFn: ({ signal }) => getHomeActivity(withLimit, signal),
    staleTime: ACTIVITY_STALE_TIME,
    enabled,
  });
}

export function homeLoopExecutionsSummaryOptions(request: HomeSummaryRequest, enabled = true) {
  return queryOptions({
    queryKey: dashboardKeys.loopExecutionsSummary(
      request.scope,
      request.endedSince,
      request.profileScope,
      request.tz
    ),
    queryFn: ({ signal }) => getHomeLoopExecutionsSummary(request, signal),
    staleTime: OVERVIEW_STALE_TIME,
    refetchInterval: OVERVIEW_REFETCH_INTERVAL,
    enabled,
  });
}

export function homeFinishedSessionsSummaryOptions(request: HomeSummaryRequest, enabled = true) {
  return queryOptions({
    queryKey: dashboardKeys.finishedSessionsSummary(
      request.scope,
      request.endedSince,
      request.profileScope,
      request.tz
    ),
    queryFn: ({ signal }) => getHomeFinishedSessionsSummary(request, signal),
    staleTime: OVERVIEW_STALE_TIME,
    refetchInterval: OVERVIEW_REFETCH_INTERVAL,
    enabled,
  });
}

export function homeLoopAttentionNodesOptions(
  target: LoopBreadthTarget,
  profileScope: ProfileScopeParams,
  enabled = true,
  refetchInterval: number | false = ATTENTION_NODES_REFETCH_INTERVAL
) {
  const aggregate = target.kind === "aggregate";
  return queryOptions({
    queryKey: dashboardKeys.attentionNodes(target, profileScope),
    queryFn: ({ signal }) =>
      listHomeAttentionLoopNodes(target, profileScope, NEEDS_YOU_LOOP_NODE_LIMIT, signal),
    staleTime: ATTENTION_NODES_STALE_TIME,
    refetchInterval,
    enabled: (aggregate || Boolean(target.workspaceId)) && enabled,
  });
}

/**
 * The catalog of first tasks. Each task carries the identity of the preview on screen, so the
 * catalog never changes behind the person: only an explicit refetch replaces it, and the daemon
 * refuses a start when the preview is old.
 */
export function firstTaskCatalogOptions(
  scope: FirstTaskScope,
  locale: string,
  provider: string | null,
  enabled = true
) {
  const queryKey = dashboardKeys.firstTaskCatalog(scope, locale, provider);
  const samePopulation = JSON.stringify(queryKey.slice(0, -1));
  return queryOptions({
    queryKey,
    queryFn: ({ signal }) => listFirstTasks(scope, { locale, provider }, signal),
    // Only the provider may differ: a new project, profile or language shows nothing old.
    placeholderData: (previous, previousQuery) =>
      JSON.stringify(previousQuery?.queryKey.slice(0, -1)) === samePopulation
        ? previous
        : undefined,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
    retry: false,
    enabled,
  });
}

export const FIRST_TASK_RUN_REFETCH_INTERVAL = 1_500;

export function firstTaskRunOptions(scope: FirstTaskScope, id: string, enabled = true) {
  return queryOptions({
    queryKey: dashboardKeys.firstTaskRun(scope, id),
    queryFn: ({ signal }) => getFirstTaskRun(scope, id, signal),
    refetchInterval: query =>
      query.state.data?.state === "running" ? FIRST_TASK_RUN_REFETCH_INTERVAL : false,
    retry: false,
    enabled: enabled && id !== "",
  });
}
