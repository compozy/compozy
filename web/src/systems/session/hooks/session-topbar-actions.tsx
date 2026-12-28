import type { SessionWorktreeRecovery } from "../components/session-worktree-binding-chip";
import type { SessionBrowserProps } from "../components/session-browser-actions";
import type { SessionTerminalProps } from "../components/session-terminal-actions";
import type { WorktreePayload } from "@/systems/workspace";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { PullRequestExitPlanView } from "../lib/pull-request-actions";
import type { SessionLinkedWorkItem } from "../lib/session-linked-work";
import type { SessionOriginView } from "../lib/session-origin";
import { isUserControllableSession } from "../lib/session-running";
import type { SessionPayload } from "../types";
import type { SessionLinkedWorkModel } from "./use-session-linked-work";

interface SessionTopbarWorktreeBinding {
  recovery?: SessionWorktreeRecovery;
  worktreeId: string;
  worktree: WorktreePayload | undefined;
  onOpenContext?: () => void;
  onResolve?: () => void;
}

/** The bound managed worktree's exit plan, offered first in the PR chip menu. */
interface SessionTopbarPullRequestExit {
  plan?: PullRequestExitPlanView;
  running: boolean;
  onAction: (action: string) => void;
}

/** The explicit PR refresh, owned by the window that holds the session's reads. */
interface SessionTopbarPullRequestRefresh {
  refreshing: boolean;
  refresh: () => void;
}

export interface UseSessionTopbarSlotInput {
  browser?: SessionBrowserProps & { windowId: string };
  terminal?: SessionTerminalProps & { windowId: string; shortcut?: string };
  /** Absent for an unbound session — absence is the signal, not a placeholder. */
  worktreeBinding?: SessionTopbarWorktreeBinding;
  session: SessionPayload;
  /** The session is an always-on main, also where this device may not read the instance. */
  alwaysOnMain?: boolean;
  isStopping: boolean;
  isUnarchiving: boolean;
  inspectorOpen: boolean;
  /** The Review panel (Changes); its toggle is absent for a session without a file root. */
  reviewOpen: boolean;
  onReviewToggle: () => void;
  /** The Always-On Companion panel (`_uiux.md` S3): shown only on always-on main sessions. */
  companionOpen?: boolean;
  companionAttention?: boolean;
  companionCount?: number;
  onCompanionToggle?: () => void;
  /** The side chats toggle (`_uiux.md` S3): absent where the session can't hold side chats. */
  sideChatsControl?: {
    /** A side chat or one of its subagents waits on you. */
    attention: boolean;
    /** Open side chats. */
    count: number;
    /** Open side chats that answer or whose subagents work. */
    runningCount: number;
    /** Open side chats with a reply you have not seen. */
    unreadCount: number;
    name: string;
    testId: string;
    onToggle: () => void;
    open: boolean;
    shortcut?: string;
  };
  /** The case the session worked on. Absent when there is none. */
  caseChip?: React.ReactNode;
  /** The extension menu is absent when the session has no panels. */
  panelsControl?: React.ReactNode;
  sidebarOpen: boolean;
  /** Absent for workspace-root sessions: commit/push/create-PR never appear there. */
  pullRequestExit?: SessionTopbarPullRequestExit;
  pullRequestRefresh?: SessionTopbarPullRequestRefresh;
  linkedWork: SessionLinkedWorkModel;
  /** Opens the worktree a linked item lives in, when this client can show it. */
  worktreeAction?: (item: SessionLinkedWorkItem) => (() => void) | undefined;
  onOpenSession?: (sessionId: string) => void;
  /** Sends one normal user prompt to this session; it queues while a turn runs. */
  onSendPrompt?: (text: string) => void;
  /** Undefined until Goal presence is known; stopping still explains that any Goal will pause. */
  hasLiveGoal?: boolean;
  /** The connection chip (S4): mounts in the status slot's reserved trailing position, before the actions. */
  transportChip?: React.ReactNode;
  windowLive?: boolean;
  onInspectorToggle: () => void;
  /**
   * The composer carries the context control that opens and closes the inspector (#1487). A window
   * without it (a read-only superseded session) keeps the inspector toggle in the head instead.
   * Defaults to true.
   */
  composerContextControl?: boolean;
  onSidebarToggle: () => void;
  onStop: (processes?: SessionProcessPolicy, includeChildren?: boolean) => void;
  onUnarchive: () => void;
  /** Continued/forked origin shown as the status-line pill. */
  origin?: SessionOriginView | null;
  onOpenOriginSource?: (sessionId: string) => void;
}

export function sessionTopbarActions({
  session,
  isStopping,
  isUnarchiving,
}: UseSessionTopbarSlotInput) {
  const isActive = session.state === "active" || session.state === "starting";
  const isArchived = session.archived_at !== null;
  const lifecycleControllable = isUserControllableSession(session);
  const showUnarchiveAction = lifecycleControllable && isArchived;
  const showStopAction = lifecycleControllable && isActive && !isArchived;
  const controlsBusy = isStopping || isUnarchiving;

  return {
    lifecycleControllable,
    showUnarchiveAction,
    showStopAction,
    controlsBusy,
  };
}
