import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { SessionBrowserActions } from "../components/session-browser-actions";
import { SessionTerminalActions } from "../components/session-terminal-actions";
import { useCallback, useState } from "react";
import { AgentAvatar, Pill, StateGlyph, useTopbarSlot } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { computerCanOperateSessions } from "@/systems/computers";
import { useRemoteSessionTopbar } from "./use-remote-session-topbar";
import type { RemoteSessionHeaderControls } from "../components/session-remote-topbar-actions";
import {
  agentAvatarAppearance,
  agentInstanceAvatarState,
  alwaysOnMainInstance,
  useAgentInstances,
} from "@/systems/agent";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { profileSpriteUrl } from "@/systems/profiles";
import {
  WorkspaceBadge,
  toWorktreeDisplayState,
  useWorkspaces,
  workspaceBadgeIdentity,
} from "@/systems/workspace";

import {
  SessionLinkedWorkStatus,
  type SessionLinkedWorkListProps,
  type SessionLinkedWorkStatusProps,
} from "../components/session-linked-work/session-linked-work-header";
import { useMeasuredWidth } from "@/hooks/use-measured-width";
import { SessionListHeadStart } from "../components/session-board/session-list-head-start";
import { SessionActionsMenu } from "../components/session-actions-menu";
import { SessionOriginPill } from "../components/session-origin-pill";
import { SessionPrimaryAction } from "../components/session-primary-action";
import { SessionStatusLine } from "../components/session-status-line";
import { isSessionWindowPhone } from "../lib/session-sidebar-width";
import { sessionTransportChip } from "../lib/session-transport";
import { useTransportGraceElapsed } from "./use-transport-grace-elapsed";
import { useSessionMoveStatus } from "./use-session-move-status";
import { useSessionSidebarState } from "./use-session-sidebar-state";

import { useSessionDisplayTitle } from "./use-session-display-title";
import { sessionTopbarActions, type UseSessionTopbarSlotInput } from "./session-topbar-actions";
import { sessionBadgeOf, sessionBadgeSignal } from "../lib/session-badge";
import { isOwnBranch } from "../lib/session-linked-work";
import { sessionPullRequestFacts, sessionWaitingOn } from "../lib/session-pull-request";
import { requestSessionLinkDialog } from "./use-session-link-dialog";
import { requestSessionReviewChanges } from "./use-session-review-panel-state";
import { sessionHasFileRoot } from "../lib/session-file-root";
import { SessionWorktreeBindingChip } from "../components/session-worktree-binding-chip";
import { SessionTransportContext } from "../lib/session-transcript-thread-context-value";
import { useSessionTransportState } from "./use-session-transcript-thread-messages";
import { SessionUnrestrictedBadge } from "../components/session-unrestricted-badge";
import { useSessionWindowViewState } from "./use-session-window-view-state";
import { useSessionWindowPresentation } from "./use-session-window-presentation";
import { sessionIsUnrestricted } from "../lib/session-unrestricted";

/** The linked work list's props: what it shows, where the session runs, what a row can do. */
function useLinkedWorkList(
  input: UseSessionTopbarSlotInput,
  controllable: boolean,
  canReview: boolean,
  workspaceNames: ReadonlyMap<string, string>
): SessionLinkedWorkListProps {
  const { session, worktreeBinding, linkedWork, pullRequestRefresh } = input;
  const computerId = useCurrentComputerId();
  const { label: agentLabel } = useAgentIdentityView(session.agent_name, {
    enabled: Boolean(session.agent_name),
    workspace: session.workspace_id,
    profile: session.profile_name,
    computerId,
  });
  return {
    items: linkedWork.items,
    runsIn: worktreeBinding
      ? { kind: "worktree", name: worktreeBinding.worktree?.name ?? worktreeBinding.worktreeId }
      : {
          kind: "project",
          name:
            workspaceNames.get(session.workspace_id ?? "") ??
            session.workspace_path ??
            session.workspace_id ??
            "",
        },
    agentLabel,
    actions: {
      controllable,
      isOwn: item => isOwnBranch(item, session),
      refreshing: linkedWork.refreshing,
      onLink: () => requestSessionLinkDialog(session.id, computerId),
      onUnlink: linkedWork.unlink,
      onOpenSession: id => input.onOpenSession?.(id),
      onRefresh: item => {
        if (pullRequestRefresh && isOwnBranch(item, session)) pullRequestRefresh.refresh();
        else linkedWork.refresh(item);
      },
      onPrompt: input.onSendPrompt,
      ...(input.worktreeAction ? { worktreeAction: input.worktreeAction } : {}),
      // The session's own branch diff (US-007.AC-8): Branch scope, absent in user scope.
      ...(canReview
        ? {
            onReviewChanges: () => requestSessionReviewChanges(session.id, { scope: "branch" }),
          }
        : {}),
    },
  };
}

/** The delivery actions a chip carries for the session's own branch. */
function ownChipActions(
  { session, worktreeBinding, pullRequestExit, pullRequestRefresh }: UseSessionTopbarSlotInput,
  canReview: boolean
): SessionLinkedWorkStatusProps["ownChip"] {
  return {
    // The session's own branch diff (US-007.AC-8): Branch scope, absent in user scope.
    onOpenWorktree: worktreeBinding?.onOpenContext,
    onReviewChanges: canReview
      ? () => requestSessionReviewChanges(session.id, { scope: "branch" })
      : undefined,
    exitPlan: pullRequestExit?.plan,
    exitRunning: pullRequestExit?.running ?? false,
    onExitAction: pullRequestExit?.onAction,
    onRefresh: pullRequestRefresh?.refresh,
    refreshing: pullRequestRefresh?.refreshing ?? false,
  };
}

/** The window, including a split pane, owns its breakpoints independently of the desktop. */
function useSessionHeadLayout(sidebarOpen: boolean) {
  const [head, setHead] = useState<HTMLElement | null>(null);
  const triggerRef = useCallback((button: HTMLButtonElement | null) => {
    setHead(button?.closest("header") ?? null);
  }, []);
  const width = useMeasuredWidth(head);
  const { width: savedWidth } = useSessionSidebarState();
  const railWidth = width === null ? savedWidth : Math.min(savedWidth, width / 2);
  const phone = isSessionWindowPhone(width);
  const compact = width !== null && width < 1040;
  const wide = width === null || width >= 1280;
  const roomy = !compact && (!sidebarOpen || wide);
  return { triggerRef, phone, compact, wide, roomy, railWidth };
}

function sessionAccess(
  { session, worktreeBinding }: UseSessionTopbarSlotInput,
  remote: RemoteSessionHeaderControls | null,
  isRemote: boolean
) {
  const remoteUnavailable = remote?.disabled ?? false;
  const canOperate =
    !remoteUnavailable && computerCanOperateSessions(remote?.computer.scopes, !isRemote);
  const canReadFiles =
    sessionHasFileRoot(session.workspace_id) &&
    (!isRemote || Boolean(remote?.computer.scopes.includes("files:read")));
  const worktreeBlocked = Boolean(
    worktreeBinding &&
    (worktreeBinding.recovery ||
      !worktreeBinding.worktree ||
      toWorktreeDisplayState(worktreeBinding.worktree) !== "ready")
  );
  return {
    canReadFiles,
    canOperate,
    remoteUnavailable,
    worktreeBlocked,
    canReview: canReadFiles && !worktreeBlocked && !remoteUnavailable,
  };
}

function useSessionNotices(
  input: UseSessionTopbarSlotInput,
  access: ReturnType<typeof sessionAccess>
) {
  const { session } = input;
  const { remoteUnavailable, worktreeBlocked } = access;
  const { move, movedTo } = useSessionMoveStatus(session);
  const unrestricted = sessionIsUnrestricted(session);
  const transport = useSessionTransportState();
  const graceElapsed = useTransportGraceElapsed(transport.degradedAt);
  const connection =
    input.transportChip &&
    sessionTransportChip(transport, {
      graceElapsed,
      windowLive: input.windowLive ?? true,
    });
  const hasNotices = Boolean(
    move ||
    movedTo ||
    unrestricted ||
    worktreeBlocked ||
    connection ||
    session.archived_at !== null ||
    remoteUnavailable
  );

  return { move, movedTo, unrestricted, transport, connection, hasNotices };
}

function sessionVisibility(
  input: UseSessionTopbarSlotInput,
  layout: ReturnType<typeof useSessionHeadLayout>,
  access: ReturnType<typeof sessionAccess>,
  signals: ReturnType<typeof useSessionNotices>,
  alwaysOn: boolean
) {
  const { origin, session, linkedWork } = input;
  const { connection, hasNotices } = signals;
  const { remoteUnavailable, worktreeBlocked } = access;
  const { phone, compact, wide, roomy } = layout;
  const showOrigin = Boolean(origin) && !phone && (!connection || wide);
  const showComputer = remoteUnavailable || (roomy && !origin && !hasNotices);
  const hasWork =
    !alwaysOn && Boolean(linkedWork.count.total || (session.branch && session.pull_request_lookup));
  const inlineWork =
    hasWork && !phone && !worktreeBlocked && !remoteUnavailable && (!compact || !hasNotices);

  return { showOrigin, showComputer, inlineWork, hasWork };
}

function sessionNotices(
  input: UseSessionTopbarSlotInput,
  signals: ReturnType<typeof useSessionNotices>,
  computer: React.ReactNode
) {
  const { session, worktreeBinding } = input;
  const { move, movedTo, unrestricted, transport } = signals;
  // The slot renders outside this window's runtime. Carry its own stream snapshot with the chip.
  return (
    <>
      <SessionStatusLine session={session} move={move} movedTo={movedTo} showState={false} />
      {unrestricted && <SessionUnrestrictedBadge data-testid="session-topbar-unrestricted" />}
      {worktreeBinding && <SessionWorktreeBindingChip compact {...worktreeBinding} />}
      {input.transportChip && (
        <SessionTransportContext.Provider value={transport}>
          {input.transportChip}
        </SessionTransportContext.Provider>
      )}
      {computer}
    </>
  );
}

function sessionActionsAllowed(
  input: UseSessionTopbarSlotInput,
  canControl: boolean,
  signals: ReturnType<typeof useSessionNotices>,
  alwaysOn: boolean,
  actions: ReturnType<typeof sessionTopbarActions>
) {
  const { move, movedTo } = signals;
  const canStop =
    !alwaysOn &&
    canControl &&
    actions.showStopAction &&
    !movedTo &&
    (!move || move.phase === "after-turn") &&
    input.composerContextControl !== false;

  return {
    canStop,
    canUnarchive: actions.showUnarchiveAction && canControl && !alwaysOn && !movedTo,
  };
}

function linkedWorkControl(
  input: UseSessionTopbarSlotInput,
  linkedList: SessionLinkedWorkListProps,
  canReview: boolean,
  inlineWork: boolean
) {
  const { session, linkedWork } = input;
  return (
    <SessionLinkedWorkStatus
      key={session.id}
      {...linkedList}
      lead={linkedWork.lead}
      count={linkedWork.count}
      onClippedChange={inlineWork ? linkedWork.setClipped : undefined}
      ownChip={ownChipActions(input, canReview)}
      ownFacts={sessionPullRequestFacts(session)}
    />
  );
}

function useSessionTitleSlot(
  input: UseSessionTopbarSlotInput,
  layout: ReturnType<typeof useSessionHeadLayout>,
  inWindow: boolean,
  instance: ReturnType<typeof alwaysOnMainInstance>,
  identity: ReturnType<typeof workspaceBadgeIdentity>,
  showOrigin: boolean,
  title: string
) {
  const locale = useLocale();

  const { session, origin } = input;
  const { roomy, compact, phone } = layout;
  const view = useSessionWindowViewState();
  const windowScopeId = useWorktreeScopeId();
  const glyphState = sessionBadgeSignal(
    sessionBadgeOf(session),
    sessionWaitingOn(session),
    locale
  ).state;
  return {
    start: inWindow ? (
      <SessionListHeadStart
        windowId={windowScopeId}
        rail={{ open: input.sidebarOpen, toggle: input.onSidebarToggle, width: layout.railWidth }}
        view={view.view}
        onViewChange={view.setView}
        phone={phone}
        compact={compact}
      />
    ) : undefined,
    leading:
      inWindow && roomy && !instance ? (
        <WorkspaceBadge identity={identity} variant="chrome" />
      ) : null,
    glyph: instance ? (
      <AgentAvatar
        appearance={agentAvatarAppearance(instance.resolved_appearance, instance.agent_name)}
        label={instance.label}
        quietIdle
        size={20}
        spriteUrl={profileSpriteUrl}
        state={agentInstanceAvatarState(instance)}
      />
    ) : (
      <StateGlyph size="sm" state={glyphState} />
    ),
    glyphPresentation: "state" as const,
    crumb: title,
    context:
      showOrigin && origin ? (
        <SessionOriginPill compact origin={origin} onOpenSource={input.onOpenOriginSource} />
      ) : undefined,
  };
}

function workInDetails(
  { session, linkedWork }: UseSessionTopbarSlotInput,
  inline: boolean,
  work: React.ReactNode
) {
  const show = !inline || linkedWork.clipped;
  return {
    linkedWork: show ? work : null,
    prNumber: show && work && !linkedWork.count.total ? session.pull_request?.number : undefined,
  };
}

function useSessionHeader(input: UseSessionTopbarSlotInput) {
  const locale = useLocale();

  const { session } = input;
  const actions = sessionTopbarActions(input);
  const inWindow = useSessionWindowPresentation() === "window";
  const layout = useSessionHeadLayout(inWindow && input.sidebarOpen);
  const computerId = useCurrentComputerId();
  const instance = alwaysOnMainInstance(useAgentInstances(computerId), session.id);
  const alwaysOn = Boolean(instance) || input.alwaysOnMain === true;
  const workspaces = useWorkspaces({ computerId });
  const workspaceNames = new Map((workspaces.data ?? []).map(row => [row.id, row.name]));
  const identity = workspaceBadgeIdentity(session.workspace_id ?? "", workspaceNames, locale);
  const remote = useRemoteSessionTopbar(session);
  const access = sessionAccess(input, remote.controls, isRemoteComputerId(computerId));
  const { canReadFiles, worktreeBlocked, canOperate } = access;
  const canControl = actions.lifecycleControllable && canOperate;
  const { canReview } = access;
  const linkedList = useLinkedWorkList(input, canControl, canReview, workspaceNames);
  const displayTitle = useSessionDisplayTitle(session);
  const title = instance?.label ?? displayTitle;
  const signals = useSessionNotices(input, access);
  const { phone } = layout;
  const { hasNotices } = signals;
  const { showOrigin, showComputer, inlineWork, hasWork } = sessionVisibility(
    input,
    layout,
    access,
    signals,
    alwaysOn
  );
  const work = hasWork ? linkedWorkControl(input, linkedList, canReview, inlineWork) : null;
  const notices = sessionNotices(input, signals, showComputer ? remote.chip : null);
  const details = workInDetails(input, inlineWork, work);
  const { canStop, canUnarchive } = sessionActionsAllowed(
    input,
    canControl,
    signals,
    alwaysOn,
    actions
  );
  const titleSlot = useSessionTitleSlot(
    input,
    layout,
    inWindow,
    instance,
    identity,
    showOrigin,
    title
  );
  const statusSlot = noticeSlot(
    phone,
    hasNotices,
    inlineWork,
    Boolean(instance),
    work,
    notices,
    Boolean(showComputer && remote.chip)
  );
  return {
    statusSlot,
    titleSlot,
    canUnarchive,
    actions,
    menu: {
      input,
      instance,
      computerId,
      canStop,
      canOperate,
      canReadFiles,
      worktreeBlocked,
      title,
      project: identity.name,
      triggerRef: layout.triggerRef,
      agent: instance?.label ?? linkedList.agentLabel,
      computer:
        remote.chip ??
        (isRemoteComputerId(computerId)
          ? computerId
          : m.session_actions_this_computer({}, { locale })),
      remote: remote.controls,
      ...details,
    },
  };
}

/** Publish one header for the selected session. The board drawer has no list of its own. */
export function useSessionTopbarSlot(input: UseSessionTopbarSlotInput): void {
  const locale = useLocale();

  const { statusSlot, titleSlot, actions, canUnarchive, menu } = useSessionHeader(input);
  const { instance } = menu;
  useTopbarSlot({
    ...titleSlot,
    ...statusSlot,
    actions: (
      <>
        {instance && (
          <Pill
            // Always-on is the normal state, so a narrow head gives its room to the session name.
            className={instance.state === "paused" ? undefined : "@max-md/topbar:sr-only"}
            size="sm"
          >
            {instance.state === "paused"
              ? m.session_actions_paused({}, { locale })
              : m.session_actions_always_on({}, { locale })}
          </Pill>
        )}
        {input.caseChip}
        {canUnarchive && <SessionPrimaryAction {...input} {...actions} showStopAction={false} />}
        {input.browser && <SessionBrowserActions {...input.browser} agentName={menu.agent} />}
        {input.terminal && <SessionTerminalActions {...input.terminal} />}
        {input.panelsControl}
        <SessionActionsMenu key={input.session.id} {...menu} />
      </>
    ),
  });
}

function noticeSlot(
  phone: boolean,
  hasNotices: boolean,
  inlineWork: boolean,
  alwaysOn: boolean,
  work: React.ReactNode,
  notices: React.ReactNode,
  showComputer: boolean
) {
  return {
    status:
      phone && hasNotices ? undefined : (
        <>
          {inlineWork && work}
          {notices}
        </>
      ),
    toolbar: phone && hasNotices ? notices : undefined,
    actionsDivider: !phone && !alwaysOn && Boolean(inlineWork || hasNotices || showComputer),
  };
}
