import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ConnectionStatus } from "@compozy/ui";

import type { AttentionNotificationScope } from "@/systems/notifications";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { useDaemonConnectionStatus } from "@/systems/status";
import { destinationCopy, useActiveWorkspace } from "@/systems/workspace";

import { hasNoRecordedWork } from "../lib/home-overview-empty";
import { homeScopeForActiveWorkspace, type HomeScope } from "../lib/home-scope";
import type { HomeSystemModel } from "../lib/home-system";
import { homeActivityOptions, homeOverviewOptions } from "../lib/query-options";
import type {
  HomeActivityEvent,
  HomeFinishedTodayModel,
  HomeNeedsYouModel,
  HomeOutcomesModel,
  HomeOverview,
  HomeOverviewFilter,
  HomeSurfaceStatus,
  HomeUsageWindow,
  HomeWorkingNowModel,
} from "../types";
import { firstRunScopeKey, useFirstRunProgress } from "./first-run-progress-store";
import { useFirstRunTarget, type FirstRunTarget } from "./use-first-run-target";
import { useHomeAgents, type HomeAgentsModel } from "./use-home-agents";
import { useHomeAttentionActions, type HomeAttentionActions } from "./use-home-attention-actions";
import { useHomeLive } from "./use-home-live";
import { useHomeNeedsYou } from "./use-home-needs-you";
import { homePrefsStore, useHomeSystemOpen, useHomeUsageWindow } from "./use-home-prefs-store";
import { useHomeSummaries } from "./use-home-summaries";
import { useHomeSystem } from "./use-home-system";
import { useHomeWorkingNow } from "./use-home-working-now";

export interface HomeDashboardModel {
  scope: HomeScope;
  notificationScope?: AttentionNotificationScope;
  attentionActions: HomeAttentionActions;
  /** The per-profile usage breakdown belongs to the aggregate read alone (S10). */
  profileAggregate: boolean;
  connectionStatus: ConnectionStatus;
  usageWindow: HomeUsageWindow;
  setUsageWindow: (window: HomeUsageWindow) => void;
  overview: HomeOverview | undefined;
  overviewStatus: HomeSurfaceStatus;
  overviewErrorMessage: string | null;
  /** The overview and live sources report no work at all — the first-run read. */
  hasNoWork: boolean;
  /** Home has no work, or the person is in the middle of a first task. */
  showsFirstRun: boolean;
  firstRunTarget: FirstRunTarget | null;
  /** A read beside the overview reports work: Home is not a first run, whatever the overview says. */
  hasSeenWork: boolean;
  needsYou: HomeNeedsYouModel;
  outcomes: HomeOutcomesModel;
  outcomesStatus: HomeSurfaceStatus;
  outcomesErrorMessage: string | null;
  finishedToday: HomeFinishedTodayModel;
  activity: HomeActivityEvent[] | undefined;
  activityStatus: HomeSurfaceStatus;
  activityErrorMessage: string | null;
  activeWorkspaceName: string | null;
  workingNow: HomeWorkingNowModel;
  agents: HomeAgentsModel;
  system: HomeSystemModel;
  /** Daemon status has no answer yet, so the system row waits. */
  systemLoading: boolean;
  systemOpen: boolean;
  setSystemOpen: (open: boolean) => void;
}

interface UseHomeDashboardOptions {
  liveEnabled?: boolean;
}

function surfaceStatus(isLoading: boolean, isError: boolean, hasData: boolean): HomeSurfaceStatus {
  if (hasData) {
    return "ready";
  }
  if (isError) {
    return "error";
  }
  return isLoading ? "loading" : "ready";
}

function queryPresentation(
  query: Pick<UseQueryResult, "isLoading" | "isError" | "data" | "error">,
  scopeSettled: boolean
) {
  return {
    status: surfaceStatus(
      query.isLoading || !scopeSettled,
      query.isError,
      query.data !== undefined
    ),
    errorMessage: query.error instanceof Error ? query.error.message : null,
  };
}

function buildOverviewFilter(
  scope: HomeScope,
  usageWindow: HomeUsageWindow,
  destination: string,
  profileScope: ProfileScopeParams
): HomeOverviewFilter {
  const base = {
    ...scope.overview,
    usageWindow,
    receiptProfile: destination,
  };
  // Usage follows the active view: a scoped profile sees only its own
  // figures, and the aggregate sees every owner labelled (US-013).
  if ("all_profiles" in profileScope) {
    return { ...base, allProfiles: true };
  }
  return { ...base, profile: profileScope.profile };
}

function computeHasNoWork(
  overview: HomeOverview | undefined,
  workingNow: HomeWorkingNowModel,
  needsYou: HomeNeedsYouModel,
  outcomesStatus: HomeSurfaceStatus,
  outcomes: HomeOutcomesModel,
  finishedToday: HomeFinishedTodayModel
): boolean {
  if (overview === undefined || !hasNoRecordedWork(overview)) return false;
  if (workingNow.status !== "ready" || needsYou.status !== "ready" || outcomesStatus !== "ready") {
    return false;
  }
  if (finishedToday.loading || !finishedToday.sessionsKnown || !finishedToday.loopsKnown) {
    return false;
  }
  return (
    workingNow.total === 0 &&
    needsYou.total === 0 &&
    !outcomes.hasData &&
    finishedToday.sessions === 0 &&
    finishedToday.loopSteps === 0 &&
    finishedToday.failed === 0
  );
}

function computeHasSeenWork(
  workingNow: HomeWorkingNowModel,
  needsYou: HomeNeedsYouModel,
  outcomes: HomeOutcomesModel,
  finishedToday: HomeFinishedTodayModel,
  agents: HomeAgentsModel
): boolean {
  return (
    workingNow.total > 0 ||
    needsYou.total > 0 ||
    outcomes.hasData ||
    finishedToday.sessions > 0 ||
    finishedToday.loopSteps > 0 ||
    finishedToday.failed > 0 ||
    agents.rows.some(row => row.sessions > 0)
  );
}

function resolveActiveWorkspaceName(
  scope: HomeScope,
  activeWorkspaceName: string | undefined,
  locale: Locale
): string | null {
  if (scope.dataScope.kind === "project") return activeWorkspaceName ?? null;
  if (scope.dataScope.kind === "user") return destinationCopy(locale).user;
  return destinationCopy(locale).allProjects;
}

function setUsageWindowPref(nextWindow: HomeUsageWindow): void {
  homePrefsStore.trigger.usageWindowSelected({ usageWindow: nextWindow });
}

function setSystemOpenPref(open: boolean): void {
  if (open) {
    homePrefsStore.trigger.systemPanelOpened();
    return;
  }
  homePrefsStore.trigger.systemPanelClosed();
}

// Stable argument for disabled queries while workspace scope is undetermined.
const UNSETTLED_HOME_SCOPE: HomeScope = {
  dataScope: { kind: "all" },
  workspaceParam: "",
  loopTarget: { kind: "aggregate", params: { all_workspaces: true } },
  summaryScope: { all_workspaces: true },
  overview: { allWorkspaces: true },
};

export function useHomeDashboard({
  liveEnabled = true,
}: UseHomeDashboardOptions = {}): HomeDashboardModel {
  const locale = useLocale();
  const connectionStatus = useDaemonConnectionStatus();
  const { activeWorkspace, dataScope, registeredWorkspaces } = useActiveWorkspace();
  const usageWindow = useHomeUsageWindow();
  const systemOpen = useHomeSystemOpen();

  const { aggregate, params: profileScope, destination } = useProfileReadScope();
  const resolvedScope = homeScopeForActiveWorkspace(dataScope);
  const scopeSettled = resolvedScope !== null;
  const scope = resolvedScope ?? UNSETTLED_HOME_SCOPE;
  const liveReady = scopeSettled && liveEnabled;
  const workspaceNames = new Map(
    registeredWorkspaces.map(workspace => [workspace.id, workspace.name])
  );

  const overviewQuery = useQuery(
    homeOverviewOptions(
      buildOverviewFilter(scope, usageWindow, destination, profileScope),
      liveReady
    )
  );
  const activityQuery = useQuery(
    homeActivityOptions(
      // Activity is owned work, not machine state: the feed shows one profile's
      // events or the labeled aggregate, never an unscoped mix.
      { workspace_id: scope.workspaceParam || undefined, ...profileScope },
      liveReady
    )
  );

  useHomeLive({
    workspaceId: scope.workspaceParam,
    scope: profileScope,
    enabled: liveReady,
  });

  const workingNow = useHomeWorkingNow(scope, liveReady, workspaceNames);
  const needsYou = useHomeNeedsYou(scope, liveReady, workspaceNames);

  const overviewPresentation = queryPresentation(overviewQuery, scopeSettled);
  const activityPresentation = queryPresentation(activityQuery, scopeSettled);
  const overview = overviewQuery.data;

  const summaries = useHomeSummaries(scope, liveReady, overview?.today);
  const agents = useHomeAgents(liveReady);
  const systemState = useHomeSystem(
    overview?.system.hook_runs_today,
    overview?.system.hook_failures_today,
    overview?.system.retention_days,
    liveReady
  );

  const firstRunTarget = useFirstRunTarget();
  const firstRun = useFirstRunProgress(
    firstRunTarget ? firstRunScopeKey(firstRunTarget.scope) : null
  );

  const notificationScope: AttentionNotificationScope = {
    profile: destination,
    receipt_profile: destination,
    surface: "bell",
  };
  const attentionActions = useHomeAttentionActions({
    snapshot: needsYou.snapshot,
    scope: scopeSettled ? notificationScope : undefined,
  });

  const hasNoWork = computeHasNoWork(
    overview,
    workingNow,
    needsYou,
    summaries.outcomesStatus,
    summaries.outcomes,
    summaries.finishedToday
  );
  const hasSeenWork = computeHasSeenWork(
    workingNow,
    needsYou,
    summaries.outcomes,
    summaries.finishedToday,
    agents
  );

  return {
    scope,
    notificationScope,
    attentionActions,
    profileAggregate: aggregate,
    connectionStatus,
    usageWindow,
    setUsageWindow: setUsageWindowPref,
    overview,
    overviewStatus: overviewPresentation.status,
    overviewErrorMessage: overviewPresentation.errorMessage,
    hasNoWork,
    // The daemon can count the tokens of a first task as work before the person reads the result.
    showsFirstRun: hasNoWork || firstRun.started === true,
    firstRunTarget,
    hasSeenWork,
    needsYou,
    outcomes: summaries.outcomes,
    outcomesStatus: summaries.outcomesStatus,
    outcomesErrorMessage: summaries.outcomesErrorMessage,
    finishedToday: summaries.finishedToday,
    activity: activityQuery.data,
    activityStatus: activityPresentation.status,
    activityErrorMessage: activityPresentation.errorMessage,
    activeWorkspaceName: resolveActiveWorkspaceName(scope, activeWorkspace?.name, locale),
    workingNow,
    agents,
    system: systemState.system,
    systemLoading: systemState.loading,
    systemOpen,
    setSystemOpen: setSystemOpenPref,
  };
}
