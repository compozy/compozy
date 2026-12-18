import { Pill } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { WorktreePayload } from "@/systems/workspace";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { AlwaysOnAgentMenu } from "../components/always-on/always-on-agent-menu";
import {
  SessionLinkedWorkNarrowEntry,
  type SessionLinkedWorkListProps,
} from "../components/session-linked-work/session-linked-work-header";
import { SessionMarkSeenAction } from "../components/session-mark-seen-action";
import { SessionPanelToggle } from "../components/session-panel-toggle";
import { SessionPrimaryAction } from "../components/session-primary-action";
import {
  SessionRemoteTopbarActions,
  type RemoteSessionHeaderControls,
} from "../components/session-remote-topbar-actions";
import { SessionReviewPanelToggle } from "../components/session-review-panel";
import type { PullRequestExitPlanView } from "../lib/pull-request-actions";
import { sessionHasFileRoot } from "../lib/session-file-root";
import type { SessionLinkedWorkItem } from "../lib/session-linked-work";
import type { SessionOriginView } from "../lib/session-origin";
import { sessionProcessPorts, sessionRunningProcesses } from "../lib/session-processes";
import { isUserControllableSession } from "../lib/session-running";
import type { SessionPayload } from "../types";

import type { SessionLinkedWorkModel } from "./use-session-linked-work";

interface SessionTopbarWorktreeBinding {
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
  /** Absent for an unbound session — absence is the signal, not a placeholder. */
  worktreeBinding?: SessionTopbarWorktreeBinding;
  session: SessionPayload;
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
  sideChatsControl?: React.ReactNode;
  /** The extension panel toggles (ADR-011 decision 6): after Side chats, one per active panel. */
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
  onInspectorToggle: () => void;
  /**
   * The composer carries the context control that opens and closes the inspector (#1487). A window
   * without it (a read-only superseded session) keeps the inspector toggle in the head instead.
   * Defaults to true.
   */
  composerContextControl?: boolean;
  onSidebarToggle: () => void;
  onStop: (processes?: SessionProcessPolicy) => void;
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
  const showStopAction = lifecycleControllable && isActive;
  const controlsBusy = isStopping || isUnarchiving;

  return {
    lifecycleControllable,
    showUnarchiveAction,
    showStopAction,
    controlsBusy,
  };
}

/**
 * An ordinary session's head: linked work entry, remote Terminal/Files controls (scoped to the
 * remote computer's granted device scopes), run verbs, then the Changes toggle. The composer's
 * context control opens and closes the inspector; a window without one keeps the head toggle.
 */
export function sessionActions(
  input: UseSessionTopbarSlotInput,
  actions: ReturnType<typeof sessionTopbarActions>,
  linkedList: SessionLinkedWorkListProps,
  remote: RemoteSessionHeaderControls | null
) {
  const { session, linkedWork } = input;
  const hasFilesScope = !remote || remote.computer.scopes.includes("files:read");

  return (
    <>
      {linkedWork.clipped ? <SessionLinkedWorkNarrowEntry {...linkedList} /> : null}
      <SessionRemoteTopbarActions
        hasFileRoot={sessionHasFileRoot(session.workspace_id)}
        remote={remote}
      />
      <SessionMarkSeenAction session={session} />
      <SessionPrimaryAction
        key={session.id}
        {...input}
        {...actions}
        runningProcesses={sessionRunningProcesses(session)}
        processPorts={sessionProcessPorts(session)}
      />
      {hasFilesScope ? (
        <SessionReviewPanelToggle
          workspaceId={session.workspace_id}
          open={input.reviewOpen}
          onToggle={input.onReviewToggle}
        />
      ) : null}
      {input.sideChatsControl}
      {input.panelsControl}
      {input.composerContextControl === false ? (
        <SessionPanelToggle
          panel="inspector"
          open={input.inspectorOpen}
          onToggle={input.onInspectorToggle}
        />
      ) : null}
    </>
  );
}

/**
 * An always-on agent's main (#1303): the Always-on label and the agent's `…` menu, which owns its
 * lifecycle, without linked work, Stop or the Changes toggle. These actions publish with
 * `actionsDivider: false`, so they sit right after the status with no hairline between them. Its
 * composer has no context control, so a panel that is still open (a kept preference, or the
 * inspector a subagent link opened) keeps its toggle as the way to close it.
 */
export function alwaysOnMainActions(
  input: UseSessionTopbarSlotInput,
  instance: AgentInstancePayload,
  computerId: ComputerId
) {
  return (
    <>
      <Pill size="sm">Always-on</Pill>
      {input.onCompanionToggle ? (
        <SessionPanelToggle
          attention={input.companionAttention ?? instance.needs_attention}
          count={input.companionCount}
          icon="bot"
          name="Companion"
          onToggle={input.onCompanionToggle}
          open={Boolean(input.companionOpen)}
          testId="session-companion-toggle"
        />
      ) : null}
      <AlwaysOnAgentMenu instance={instance} computerId={computerId} />
      <SessionMarkSeenAction session={input.session} />
      {input.reviewOpen ? (
        <SessionPanelToggle panel="review" open onToggle={input.onReviewToggle} />
      ) : null}
      {input.inspectorOpen ? (
        <SessionPanelToggle panel="inspector" open onToggle={input.onInspectorToggle} />
      ) : null}
    </>
  );
}
