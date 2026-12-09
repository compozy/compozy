import type { QueryClient } from "@tanstack/react-query";

import { agentsListOptions } from "@/systems/agent/lib/query-options";
import { homePrefsStore } from "@/systems/dashboard/hooks/use-home-prefs-store";
import { homeScopeForActiveWorkspace } from "@/systems/dashboard/lib/home-scope";
import {
  homeOutcomesWindowStart,
  homeTodayStart,
  localTzOffsetMinutes,
} from "@/systems/dashboard/lib/home-summaries";
import {
  homeWorkingNowLoopFilters,
  homeWorkingNowSessionFilters,
} from "@/systems/dashboard/lib/home-working-now-query";
import {
  homeActivityOptions,
  homeFinishedSessionsSummaryOptions,
  homeLoopAttentionNodesOptions,
  homeLoopExecutionsSummaryOptions,
  homeOverviewOptions,
} from "@/systems/dashboard/lib/query-options";
import { loopRequestAttentionOptions, loopRunsListOptions } from "@/systems/loops";
import { readActingProfile, readProfileScopeParams } from "@/systems/profiles";
import { sessionsListOptions } from "@/systems/session";

import { resolveActiveWorkspaceSelection, settleRouteQueries } from "./-route-preload";

export async function preloadHomeRoute(queryClient: QueryClient): Promise<void> {
  await preloadHomeWorkspace(queryClient);
}

export async function preloadHomeWorkspace(queryClient: QueryClient): Promise<void> {
  const profileScope = readProfileScopeParams(queryClient);
  const usageWindow = homePrefsStore.getSnapshot().context.usageWindow;
  let resolution: Awaited<ReturnType<typeof resolveActiveWorkspaceSelection>>;
  try {
    resolution = await resolveActiveWorkspaceSelection(queryClient);
  } catch {
    // The query cache owns the failure state rendered by the page. Route
    // preloading is opportunistic and must not turn that failure into a
    // navigation error.
    return;
  }
  const scope = homeScopeForActiveWorkspace(resolution.dataScope);
  if (!scope) return;
  const agentWorkspaceId = resolution.runtimeWorkspaceId;
  if (!agentWorkspaceId) return;

  const now = new Date();
  const tzOffsetMinutes = localTzOffsetMinutes(now);
  await settleRouteQueries([
    queryClient.ensureQueryData(
      agentsListOptions(agentWorkspaceId, readActingProfile(queryClient))
    ),
    queryClient.ensureInfiniteQueryData(
      sessionsListOptions({
        ...homeWorkingNowSessionFilters(),
        ...(scope.workspaceParam
          ? { workspace_id: scope.workspaceParam }
          : { all_workspaces: true }),
        ...profileScope,
      })
    ),
    queryClient.ensureQueryData(
      homeOverviewOptions({
        ...scope.overview,
        usageWindow,
        receiptProfile: readActingProfile(queryClient),
        ...("all_profiles" in profileScope
          ? { allProfiles: true }
          : { profile: profileScope.profile }),
      })
    ),
    queryClient.ensureQueryData(
      homeActivityOptions({ workspace_id: scope.workspaceParam || undefined, ...profileScope })
    ),
    queryClient.ensureQueryData(
      loopRunsListOptions(scope.loopTarget, { ...homeWorkingNowLoopFilters(), ...profileScope })
    ),
    queryClient.ensureQueryData(loopRequestAttentionOptions(scope.loopTarget, profileScope)),
    queryClient.ensureQueryData(homeLoopAttentionNodesOptions(scope.loopTarget, profileScope)),
    queryClient.ensureQueryData(
      homeLoopExecutionsSummaryOptions({
        scope: scope.summaryScope,
        endedSince: homeOutcomesWindowStart(now),
        tzOffsetMinutes,
        profileScope,
      })
    ),
    queryClient.ensureQueryData(
      homeFinishedSessionsSummaryOptions({
        scope: scope.summaryScope,
        endedSince: homeTodayStart(now),
        tzOffsetMinutes,
        profileScope,
      })
    ),
  ]);
}
