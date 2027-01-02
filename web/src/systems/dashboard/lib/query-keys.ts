import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { PROFILE_AGGREGATE, type ProfileScopeParams } from "@/systems/profiles";
import type { LoopBreadthTarget } from "@/systems/workspace";

import type { HomeSummaryWorkspaceScope } from "./home-scope";
import type { FirstTaskScope, HomeActivityFilter, HomeOverviewFilter } from "../types";

function normalizeText(value?: string | null): string {
  return typeof value === "string" ? value : "";
}

function normalizeNumber(value?: number): string {
  return value === undefined ? "" : String(value);
}

function profileLensKey(scope: ProfileScopeParams): string {
  return "all_profiles" in scope ? PROFILE_AGGREGATE : normalizeText(scope.profile);
}

function summaryScopeKey(scope: HomeSummaryWorkspaceScope): string {
  return "all_workspaces" in scope ? "@all" : [...scope.workspace_id].sort().join(",");
}

/** Where the usage window sits in an overview key: after `["computer", id]`, the root, and the scope. */
const OVERVIEW_USAGE_WINDOW_SLOT = 5;

export const dashboardKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "dashboard"),

  overviewRoot: () => [...dashboardKeys.all, "overview"] as const,
  overview: (filters: HomeOverviewFilter = {}) =>
    [
      ...dashboardKeys.overviewRoot(),
      // `@all` cannot be a workspace id, so the aggregate never shares an entry
      // with a project or with the omission read.
      filters.allWorkspaces === true ? "@all" : normalizeText(filters.workspace),
      normalizeNumber(filters.usageWindow),
      normalizeText(filters.receiptProfile ?? filters.profile),
      // Two profiles reading the same window are two answers, never one entry.
      filters.allProfiles === true ? PROFILE_AGGREGATE : normalizeText(filters.profile),
    ] as const,

  /**
   * An overview key without its usage window: the scope and profile lens a window switch leaves
   * unchanged. Two keys with the same population read the same project and profile.
   */
  overviewPopulation: (queryKey: readonly unknown[]) =>
    queryKey.filter((_, index) => index !== OVERVIEW_USAGE_WINDOW_SLOT),

  summariesRoot: () => [...dashboardKeys.all, "summaries"] as const,
  loopExecutionsSummary: (
    scope: HomeSummaryWorkspaceScope,
    endedSince: string,
    profileScope: ProfileScopeParams,
    tz?: string
  ) =>
    [
      ...dashboardKeys.summariesRoot(),
      "loop-executions",
      summaryScopeKey(scope),
      endedSince,
      normalizeText(tz),
      profileLensKey(profileScope),
    ] as const,
  finishedSessionsSummary: (
    scope: HomeSummaryWorkspaceScope,
    endedSince: string,
    profileScope: ProfileScopeParams,
    tz?: string
  ) =>
    [
      ...dashboardKeys.summariesRoot(),
      "finished-sessions",
      summaryScopeKey(scope),
      endedSince,
      normalizeText(tz),
      profileLensKey(profileScope),
    ] as const,

  attentionNodesRoot: () => [...dashboardKeys.all, "attention-nodes"] as const,
  attentionNodes: (target: LoopBreadthTarget, profileScope: ProfileScopeParams) =>
    [
      ...dashboardKeys.attentionNodesRoot(),
      target.kind === "aggregate" ? "@all" : target.workspaceId,
      target.kind === "aggregate" ? [...(target.params.workspace_ids ?? [])].sort().join(",") : "",
      profileLensKey(profileScope),
    ] as const,

  permissionRollup: (filter: string, profile: ProfileScopeParams, tz?: string) =>
    [...dashboardKeys.all, "permission-rollup", filter, normalizeText(tz), profile] as const,
  permissionEntries: (filter: string, profile: ProfileScopeParams, tz?: string) =>
    [...dashboardKeys.all, "permission-entries", filter, normalizeText(tz), profile] as const,

  firstTasks: (scope: FirstTaskScope) =>
    [...dashboardKeys.all, "first-tasks", scope.profile, scope.workspace] as const,
  firstTaskCatalogs: (scope: FirstTaskScope) =>
    [...dashboardKeys.firstTasks(scope), "catalog"] as const,
  /** The provider is last, so one prefix names the catalog of every provider in one language. */
  firstTaskCatalog: (scope: FirstTaskScope, locale: string, provider: string | null) =>
    [...dashboardKeys.firstTaskCatalogs(scope), locale, normalizeText(provider)] as const,
  firstTaskRun: (scope: FirstTaskScope, id: string) =>
    [...dashboardKeys.firstTasks(scope), "run", id] as const,

  activityRoot: () => [...dashboardKeys.all, "activity"] as const,
  activity: (filters: HomeActivityFilter = {}) =>
    [
      ...dashboardKeys.activityRoot(),
      normalizeText(filters.workspace_id),
      normalizeNumber(filters.limit),
      // The lens partitions the feed the same way it partitions the overview:
      // one profile's events and the labeled aggregate are two answers, so a
      // switch reads a different entry rather than inheriting the last one.
      filters.all_profiles === true ? PROFILE_AGGREGATE : normalizeText(filters.profile),
    ] as const,
};
