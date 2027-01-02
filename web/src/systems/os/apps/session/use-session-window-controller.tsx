import { useSessionClearDialog } from "@/hooks/routes/use-session-clear-dialog";
import { useSessionPageControls } from "@/hooks/routes/use-session-page-controls";
import { shallowEqual } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

import { useRemoteSessionGuard, useSessionWindowBindings } from "./use-session-window-bindings";
import { useSessionWindowPullRequest } from "./use-session-window-pull-request";
import { useSessionWindowSidebar } from "./use-session-window-sidebar";
import {
  getSessionPromptRuntimeSnapshot,
  type InspectorUsage,
  isSessionTransportDisconnected,
  type SessionOriginView,
  type SessionPayload,
  SessionTransportChip,
  useSessionCommands,
  useSessionCommandCatalog,
  useSessionCompanionState,
  useSessionGoalHeader,
  useAgentMoveState,
  useSessionInspectorState,
  useSessionReviewPanelState,
  useSessionLinkedWork,
  useSessionPromptRuntimeContext,
  sessionSuccessorId,
  useSessionTopbarSlot,
  useSessionTransportState,
  useSessionWorktreeBinding,
  useSessionContext,
  useSessionUsageTurns,
} from "@/systems/session";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  alwaysOnMainInstance,
  useAgentInstancesState,
  useSessionAgentMains,
} from "@/systems/agent";
import { useSessionPanelToggleShortcut } from "@/systems/session-panels/right-region";
import { SessionCaseChip, useSessionCases } from "@/systems/cases";
import type { WorktreePayload } from "@/systems/workspace";

function toInspectorUsage(
  usage: ReturnType<typeof useSessionContext>["usage"]
): InspectorUsage | null {
  return usage
    ? {
        tokensIn: usage.input_tokens ?? undefined,
        cacheReadTokens: usage.cache_read_tokens ?? undefined,
        cacheWriteTokens: usage.cache_write_tokens ?? undefined,
        tokensOut: usage.output_tokens ?? undefined,
        totalTokens: usage.total_tokens ?? undefined,
        costUsd: usage.total_cost ?? undefined,
        costCurrency: usage.cost_currency || undefined,
        costStatus: usage.cost_status ?? undefined,
        costSource: usage.cost_source ?? undefined,
        turnCount: usage.turn_count,
        workTime: usage.work_time,
      }
    : null;
}

function buildWorktreeTopbarProps(
  workspaceId: string,
  session: SessionPayload,
  computerId: ReturnType<typeof useCurrentComputerId>,
  worktreeBinding: ReturnType<typeof useSessionWorktreeBinding>,
  onOpenWorktreeContext?: (workspaceId: string, worktree: WorktreePayload) => void,
  onResolveMissingWorktree?: (workspaceId: string, worktree: WorktreePayload) => void
) {
  const boundWorktree = worktreeBinding.worktree;
  const missing =
    session.worktree_missing ||
    boundWorktree?.state === "removed" ||
    boundWorktree?.state === "dismissed";
  return {
    worktreeAction: (item: { worktree_id?: string | null }) => {
      const worktree = worktreeBinding.worktrees.find(row => row.id === item.worktree_id);
      return worktree && onOpenWorktreeContext
        ? () => onOpenWorktreeContext(workspaceId, worktree)
        : undefined;
    },
    worktreeBinding: worktreeBinding.bound
      ? {
          worktreeId: worktreeBinding.worktreeId,
          worktree: boundWorktree,
          recovery:
            missing && worktreeBinding.bindingAvailable
              ? {
                  workspaceId,
                  sessionId: session.id,
                  computerId,
                  name: session.worktree_name ?? boundWorktree?.name,
                }
              : undefined,
          onOpenContext:
            boundWorktree && onOpenWorktreeContext
              ? () => onOpenWorktreeContext(workspaceId, boundWorktree)
              : undefined,
          onResolve:
            boundWorktree && onResolveMissingWorktree
              ? () => onResolveMissingWorktree(workspaceId, boundWorktree)
              : undefined,
        }
      : undefined,
  };
}

/**
 * Whether the instances read tells if this session is an always-on main: the read succeeded and
 * reached the session's profile. A profile the read did not ask for (another view, or an archived
 * profile under the aggregate) or could not reach leaves the answer unknown.
 */
function alwaysOnClassificationKnown(
  read: {
    settled: boolean;
    failed: boolean;
    readProfiles: readonly string[];
    unreadProfiles: readonly string[];
  },
  profile: string | null | undefined
): boolean {
  if (!read.settled || read.failed) return false;
  if (!profile) return read.unreadProfiles.length === 0;
  return read.readProfiles.includes(profile) && !read.unreadProfiles.includes(profile);
}

/**
 * Which sessions are always-on mains. A device that may not read the instances gets the mains alone
 * from the session permission, so it can classify this session without the details of the agent.
 */
function alwaysOnMainsView(
  read: ReturnType<typeof useAgentInstancesState>,
  limited: ReturnType<typeof useSessionAgentMains>,
  profile: string
) {
  const known = alwaysOnClassificationKnown(read, profile);
  if (!known && limited.mains) {
    return { mains: limited.mains, known: true, failed: false, detailsKnown: false };
  }
  return {
    mains: read.instances,
    known,
    failed: !limited.pending && (read.failed || read.unreadProfiles.includes(profile)),
    detailsKnown: known,
  };
}

const NO_PANELS: readonly string[] = [];

/** Coordinates session window reads and projects query state into inspector view models. */
export function useSessionWindowController(input: {
  windowId: string;
  sessionId: string;
  workspaceId: string;
  session: SessionPayload;
  liveDataEnabled: boolean;
  onOpenWorktreeContext?: (workspaceId: string, worktree: WorktreePayload) => void;
  onResolveMissingWorktree?: (workspaceId: string, worktree: WorktreePayload) => void;
  /** Origin chrome published into the window topbar. */
  origin?: SessionOriginView | null;
  onOpenOriginSource?: (sessionId: string) => void;
  /** The side chats head toggle, owned by the window's side chat host. */
  sideChatsControl?: Parameters<typeof useSessionTopbarSlot>[0]["sideChatsControl"];
  /** The extension panel toggles, after Side chats; owned by the panel host. */
  panelsControl?: React.ReactNode;
  /** The extension panels active on the session, in display order (`session.panel.toggle`). */
  activePanelIds?: readonly string[];
}) {
  const {
    windowId,
    sessionId,
    workspaceId,
    session,
    liveDataEnabled,
    onOpenWorktreeContext,
    onResolveMissingWorktree,
    origin,
    onOpenOriginSource,
    sideChatsControl,
    panelsControl,
    activePanelIds = NO_PANELS,
  } = input;
  const promptRuntime = useSessionPromptRuntimeContext();
  const promptRuntimeSnapshot = useSelector(
    promptRuntime,
    () => getSessionPromptRuntimeSnapshot(promptRuntime),
    shallowEqual
  );
  const controls = useSessionPageControls(sessionId, session, {
    getRuntimeSnapshot: () => getSessionPromptRuntimeSnapshot(promptRuntime),
    liveDataEnabled,
    workspaceId: session.workspace_id,
  });
  const inspector = useSessionInspectorState(sessionId);
  const review = useSessionReviewPanelState(sessionId);
  const companion = useSessionCompanionState(sessionId);
  useSessionPanelToggleShortcut({ windowId, sessionId, activePanelIds });
  const usageEnabled = liveDataEnabled || inspector.open;
  // A background tab with the inspector open still reads usage on demand, but
  // should not keep polling live usage/turns every 5s while unfocused or hidden.
  const usageOptions =
    usageEnabled && !liveDataEnabled && session.state !== "stopped"
      ? { enabled: true, poll: false }
      : { enabled: usageEnabled };
  const sessionContext = useSessionContext(sessionId, workspaceId, session.state, usageOptions);
  // Only the Context sidebar shows the per-turn rows. The composer meter needs the aggregate alone.
  const sessionUsageTurns = useSessionUsageTurns(sessionId, workspaceId, session.state, {
    ...usageOptions,
    enabled: inspector.open,
  });
  const sessionCommands = useSessionCommands(workspaceId, sessionId, { enabled: liveDataEnabled });
  // Same query key as the menu projection: one read feeds both the composer and the inspector.
  const sessionCommandCatalog = useSessionCommandCatalog(workspaceId, sessionId, {
    enabled: liveDataEnabled,
  });
  const inspectorUsage = toInspectorUsage(sessionContext.usage);
  const clearDialog = useSessionClearDialog(controls);
  const transport = useSessionTransportState();
  const sidebar = useSessionWindowSidebar({
    sessionId,
    // The list never reads "connected" under a dead stream (US-018.AC-1).
    transportDisconnected:
      transport.phase === "failed" || isSessionTransportDisconnected(transport),
    windowId,
  });
  // The strip owns Goal controls and stream reconciliation. This reader only
  // supplies activity and the session-stop consequence from the shared cache.
  const goal = useSessionGoalHeader(workspaceId, sessionId, {
    enabled: liveDataEnabled,
    stream: false,
    sessionState: session.state,
    stopping: controls.isStopping,
  });

  const computerId = useCurrentComputerId();
  const worktreeBinding = useSessionWorktreeBinding({
    workspaceId,
    worktreeId: session.worktree_id,
    computerId,
    availability: session.worktree_binding,
    commandCatalog: sessionCommands.catalog,
    enabled: liveDataEnabled,
  });

  const pullRequest = useSessionWindowPullRequest({
    session,
    workspaceId,
    worktreeId: session.worktree_id,
    bound: worktreeBinding.bound && worktreeBinding.worktree !== undefined,
    liveDataEnabled,
    running: controls.isSessionRunning,
    queuePrompt: controls.handleQueuePrompt,
  });

  const instancesRead = useAgentInstancesState(computerId);
  const limitedMains = useSessionAgentMains(
    session.profile_name,
    computerId,
    instancesRead.refused
  );
  const alwaysOnMains = alwaysOnMainsView(instancesRead, limitedMains, session.profile_name);
  const alwaysOnInstance = alwaysOnMainInstance(instancesRead.instances, session.id) ?? null;
  const alwaysOnMain = alwaysOnMains.mains.some(main => main.main_session_id === session.id);
  const successorId = sessionSuccessorId(session, alwaysOnMains.mains);
  const agentMove = useAgentMoveState({
    session,
    instance: alwaysOnInstance,
    listKnown: alwaysOnMains.detailsKnown,
    computerId,
    superseded: successorId !== null,
  });
  const linkedWork = useSessionLinkedWork({ session, workspaceId, enabled: liveDataEnabled });
  const remoteGuard = useRemoteSessionGuard();
  const worktreeSlot = buildWorktreeTopbarProps(
    workspaceId,
    session,
    computerId,
    worktreeBinding,
    onOpenWorktreeContext,
    onResolveMissingWorktree
  );

  const summary = session.instance_summary;
  const companionCount = summary
    ? (summary.pending_proposals_count ?? 0) +
      (summary.pending_skill_reviews_count ?? 0) +
      (summary.unread_failures_count ?? 0)
    : undefined;

  const { browser, terminal } = useSessionWindowBindings({
    windowId,
    session,
    workspaceId,
    guard: remoteGuard,
    enabled: liveDataEnabled,
    successorId,
  });

  const sessionCases = useSessionCases(sessionId, { enabled: liveDataEnabled });
  useSessionTopbarSlot({
    caseChip: <SessionCaseChip cases={sessionCases} sessionId={sessionId} />,
    browser,
    terminal,
    session,
    alwaysOnMain,
    pullRequestExit: pullRequest.pullRequestExit,
    pullRequestRefresh: pullRequest.pullRequestRefresh,
    onSendPrompt: pullRequest.onSendPrompt,
    linkedWork,
    worktreeAction: worktreeSlot.worktreeAction,
    onOpenSession: id =>
      sidebar.openSession(
        {
          sessionId: id,
          agentName: "",
          workspaceId,
          ...(isRemoteComputerId(computerId) ? { computerId } : {}),
        },
        { newWindow: false }
      ),
    worktreeBinding: worktreeSlot.worktreeBinding,
    isStopping: controls.isStopping,
    isUnarchiving: controls.isUnarchiving,
    inspectorOpen: inspector.open,
    reviewOpen: review.open,
    onReviewToggle: review.toggle,
    companionOpen: companion.open,
    companionAttention: alwaysOnInstance?.needs_attention ?? false,
    companionCount,
    onCompanionToggle: companion.toggle,
    sideChatsControl,
    panelsControl,
    sidebarOpen: sidebar.open,
    onSidebarToggle: sidebar.toggle,
    windowLive: liveDataEnabled,
    transportChip: <SessionTransportChip windowLive={liveDataEnabled} />,
    hasLiveGoal: goal.hasLiveGoal,
    onInspectorToggle: inspector.toggle,
    // A superseded session's window is read-only: no composer, so no composer context control.
    composerContextControl: successorId === null,
    onStop: controls.handleStop,
    onUnarchive: controls.handleUnarchive,
    origin,
    onOpenOriginSource,
  });

  return {
    browser,
    controls,
    inspector,
    review,
    companion,
    sidebar,
    sessionContext,
    sessionUsageTurns,
    inspectorUsage,
    clearDialog,
    commandCatalog: sessionCommands.catalog,
    commandCatalogStatus: sessionCommands.isPending ? ("loading" as const) : ("ready" as const),
    sessionCommandCatalog: sessionCommandCatalog.data,
    sessionCommandCatalogLoading: sessionCommandCatalog.isLoading,
    refreshCommandCatalog: () => {
      void sessionCommands.refetch();
    },
    worktreeBinding,
    onSendPrompt: pullRequest.onSendPrompt,
    successorId,
    /** An always-on agent's current main: its window drops the message trail and context meter. */
    alwaysOnMain,
    alwaysOnInstance,
    /** The move that holds the agent of this session, or the computer that it moved to. */
    agentMove,
    /** Whether `alwaysOnMain` is known: a read of the mains succeeded and reached this profile. */
    alwaysOnMainKnown: alwaysOnMains.known,
    /** Whether a null `alwaysOnInstance` means "none here", not "this device may not read it". */
    alwaysOnInstanceKnown: alwaysOnMains.detailsKnown,
    alwaysOnMainReadFailed: alwaysOnMains.failed,
    /** Dialogs and progress of an exit action started from the PR chip. */
    pullRequestExitSurface: pullRequest.exitSurface,
    promptRuntimeSnapshot,
    activityGoal: goal.ownSnapshot,
    ...remoteGuard,
  };
}
