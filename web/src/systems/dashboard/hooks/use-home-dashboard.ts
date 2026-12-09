import { useQuery, type UseQueryResult } from "@tanstack/react-query";
import type { ConnectionStatus } from "@compozy/ui";

import type { AttentionNotificationScope } from "@/systems/notifications";
import { useProfileReadScope } from "@/systems/profiles";
import { useDaemonConnectionStatus } from "@/systems/status";
import { DESTINATION_COPY, useActiveWorkspace } from "@/systems/workspace";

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
  HomeSurfaceStatus,
  HomeUsageWindow,
  HomeWorkingNowModel,
} from "../types";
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
  const connectionStatus = useDaemonConnectionStatus();
  const { activeWorkspace, dataScope, registeredWorkspaces } = useActiveWorkspace();
  const usageWindow = useHomeUsageWindow();
  const systemOpen = useHomeSystemOpen();

  const { aggregate, params: profileScope, destination } = useProfileReadScope();
  const resolvedScope = homeScopeForActiveWorkspace(dataScope);
  const scopeSettled = resolvedScope !== null;
  const scope = resolvedScope ?? UNSETTLED_HOME_SCOPE;
  const workspaceNames = new Map(
    registeredWorkspaces.map(workspace => [workspace.id, workspace.name])
  );

  const overviewQuery = useQuery(
    homeOverviewOptions(
      {
        ...scope.overview,
        usageWindow,
        receiptProfile: destination,
        // Usage follows the active view: a scoped profile sees only its own
        // figures, and the aggregate sees every owner labelled (US-013).
        ...("all_profiles" in profileScope
          ? { allProfiles: true }
          : { profile: profileScope.profile }),
      },
      scopeSettled
    )
  );
  const activityQuery = useQuery(
    homeActivityOptions(
      // Activity is owned work, not machine state: the feed shows one profile's
      // events or the labeled aggregate, never an unscoped mix.
      { workspace_id: scope.workspaceParam || undefined, ...profileScope },
      scopeSettled
    )
  );

  useHomeLive({
    workspaceId: scope.workspaceParam,
    scope: profileScope,
    enabled: scopeSettled && liveEnabled,
  });

  const workingNow = useHomeWorkingNow(scope, scopeSettled && liveEnabled, workspaceNames);
  const needsYou = useHomeNeedsYou(scope, scopeSettled && liveEnabled, workspaceNames);

  const overviewPresentation = queryPresentation(overviewQuery, scopeSettled);
  const activityPresentation = queryPresentation(activityQuery, scopeSettled);
  const overview = overviewQuery.data;

  const { outcomes, outcomesStatus, outcomesErrorMessage, finishedToday } = useHomeSummaries(
    scope,
    scopeSettled,
    overview?.today
  );
  const agents = useHomeAgents();
  const { system, loading: systemLoading } = useHomeSystem(
    overview?.system.hook_runs_today,
    overview?.system.hook_failures_today,
    overview?.system.retention_days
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

  const hasNoWork =
    overview !== undefined &&
    hasNoRecordedWork(overview) &&
    workingNow.status === "ready" &&
    needsYou.status === "ready" &&
    outcomesStatus === "ready" &&
    !finishedToday.loading &&
    finishedToday.sessionsKnown &&
    finishedToday.loopsKnown &&
    workingNow.total === 0 &&
    needsYou.total === 0 &&
    !outcomes.hasData &&
    finishedToday.sessions === 0 &&
    finishedToday.loopSteps === 0 &&
    finishedToday.failed === 0;

  return {
    scope,
    notificationScope,
    attentionActions,
    profileAggregate: aggregate,
    connectionStatus,
    usageWindow,
    setUsageWindow: nextWindow =>
      homePrefsStore.trigger.usageWindowSelected({ usageWindow: nextWindow }),
    overview,
    overviewStatus: overviewPresentation.status,
    overviewErrorMessage: overviewPresentation.errorMessage,
    hasNoWork,
    needsYou,
    outcomes,
    outcomesStatus,
    outcomesErrorMessage,
    finishedToday,
    activity: activityQuery.data,
    activityStatus: activityPresentation.status,
    activityErrorMessage: activityPresentation.errorMessage,
    activeWorkspaceName:
      scope.dataScope.kind === "project"
        ? (activeWorkspace?.name ?? null)
        : scope.dataScope.kind === "user"
          ? DESTINATION_COPY.user
          : DESTINATION_COPY.allProjects,
    workingNow,
    agents,
    system,
    systemLoading,
    systemOpen,
    setSystemOpen: open => {
      if (open) {
        homePrefsStore.trigger.systemPanelOpened();
        return;
      }
      homePrefsStore.trigger.systemPanelClosed();
    },
  };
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
