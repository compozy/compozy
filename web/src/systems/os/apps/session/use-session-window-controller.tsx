import { useSessionClearDialog } from "@/hooks/routes/use-session-clear-dialog";
import { useSessionPageControls } from "@/hooks/routes/use-session-page-controls";
import { shallowEqual } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

import { useShortcutActionLabel } from "./hooks/use-shortcut-action-label";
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
  useSessionInspectorState,
  useSessionReviewPanelState,
  useSessionLinkedWork,
  useSessionPromptRuntimeContext,
  sessionSuccessorId,
  sessionTreeRootId,
  useSessionTopbarSlot,
  useSessionTransportState,
  useSessionWorktreeBinding,
  useSessionContext,
  useSessionUsageTurns,
} from "@/systems/session";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { findComputerById, useComputers } from "@/systems/computers";
import { alwaysOnMainInstance, useAgentInstancesState } from "@/systems/agent";
import { useSessionPanelToggleShortcut } from "@/systems/session-panels/right-region";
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

function useRemoteSessionGuard() {
  const computerId = useCurrentComputerId();
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const remoteComputer = isRemote ? findComputerById(computers.computers, computerId) : undefined;
  const scopes: readonly string[] = remoteComputer?.scopes ?? [];
  return {
    browserRead:
      !isRemote || scopes.includes("browsers:read") || scopes.includes("browsers:operate"),
    browserOperate: !isRemote || scopes.includes("browsers:operate"),
    // One scope covers the reads and the controls of another computer's terminals.
    terminalOperate: !isRemote || scopes.includes("terminal:operate"),
    remoteOfflineComputerName:
      isRemote && remoteComputer?.status === "offline" ? remoteComputer.name : null,
    remoteEntitlementPausedComputerName:
      isRemote && remoteComputer?.status === "needs_pro" ? remoteComputer.name : null,
  };
}

type SessionBrowserBinding = NonNullable<Parameters<typeof useSessionTopbarSlot>[0]["browser"]>;

type SessionTerminalBinding = NonNullable<Parameters<typeof useSessionTopbarSlot>[0]["terminal"]>;

interface SessionBindingInput<Binding> {
  enabled: boolean;
  guard: ReturnType<typeof useRemoteSessionGuard>;
  binding: Omit<Binding, "readOnly">;
  successorId: string | null | undefined;
  archivedAt: string | null | undefined;
}

function computerAnswers(guard: ReturnType<typeof useRemoteSessionGuard>): boolean {
  return !guard.remoteOfflineComputerName && !guard.remoteEntitlementPausedComputerName;
}

function buildSessionTerminalBinding({
  enabled,
  guard,
  binding,
  successorId,
  archivedAt,
}: SessionBindingInput<SessionTerminalBinding>): SessionTerminalBinding | undefined {
  if (!enabled || !guard.terminalOperate || !computerAnswers(guard)) return undefined;
  return { ...binding, readOnly: Boolean(successorId || archivedAt) };
}

function buildSessionBrowserBinding(
  input: SessionBindingInput<SessionBrowserBinding>
): SessionBrowserBinding | undefined {
  const { guard } = input;
  if (!input.enabled || !guard.browserRead || !computerAnswers(guard)) return undefined;
  const inactive = Boolean(input.successorId || input.archivedAt);
  return { ...input.binding, readOnly: !guard.browserOperate || inactive };
}

function buildWorktreeTopbarProps(
  workspaceId: string,
  worktreeBinding: ReturnType<typeof useSessionWorktreeBinding>,
  onOpenWorktreeContext?: (workspaceId: string, worktree: WorktreePayload) => void,
  onResolveMissingWorktree?: (workspaceId: string, worktree: WorktreePayload) => void
) {
  const boundWorktree = worktreeBinding.worktree;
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
  const sessionUsageTurns = useSessionUsageTurns(
    sessionId,
    workspaceId,
    session.state,
    usageOptions
  );
  const sessionCommands = useSessionCommands(workspaceId, sessionId, { enabled: liveDataEnabled });
  // Same query key as the menu projection: one read feeds both the composer and the inspector.
  const sessionCommandCatalog = useSessionCommandCatalog(workspaceId, sessionId, {
    enabled: liveDataEnabled,
  });
  const inspectorUsage = toInspectorUsage(sessionContext.usage);
  const clearDialog = useSessionClearDialog(controls.handleClear);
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
  const instances = instancesRead.instances;
  const alwaysOnInstance = alwaysOnMainInstance(instances, session.id) ?? null;
  const successorId = sessionSuccessorId(session, instances);
  const linkedWork = useSessionLinkedWork({ session, workspaceId, enabled: liveDataEnabled });
  const remoteGuard = useRemoteSessionGuard();
  const worktreeSlot = buildWorktreeTopbarProps(
    workspaceId,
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

  const browser = buildSessionBrowserBinding({
    enabled: liveDataEnabled,
    guard: remoteGuard,
    binding: {
      windowId,
      scope: { workspaceId, computerId, profile: session.profile_name },
      sessionId,
      homeSessionId: sessionTreeRootId(session),
    },
    successorId,
    archivedAt: session.archived_at,
  });

  const terminalShortcut = useShortcutActionLabel("session.terminal.toggle");
  const terminal = buildSessionTerminalBinding({
    enabled: liveDataEnabled,
    guard: remoteGuard,
    binding: {
      windowId,
      scope: { workspaceId, computerId, profile: session.profile_name },
      sessionId,
      worktreeId: session.worktree_id,
      shortcut: terminalShortcut ?? undefined,
    },
    successorId,
    archivedAt: session.archived_at,
  });

  useSessionTopbarSlot({
    browser,
    terminal,
    session,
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
    alwaysOnMain: alwaysOnInstance !== null,
    alwaysOnInstance,
    /** Whether `alwaysOnMain` is known: the instances read succeeded and reached this profile. */
    alwaysOnMainKnown: alwaysOnClassificationKnown(instancesRead, session.profile_name),
    alwaysOnMainReadFailed:
      instancesRead.failed || instancesRead.unreadProfiles.includes(session.profile_name),
    /** Dialogs and progress of an exit action started from the PR chip. */
    pullRequestExitSurface: pullRequest.exitSurface,
    promptRuntimeSnapshot,
    activityGoal: goal.snapshot,
    ...remoteGuard,
  };
}
