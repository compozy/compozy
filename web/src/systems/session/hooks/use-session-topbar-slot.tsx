import { use, useCallback, useState } from "react";
import { AgentAvatar, Pill, StateGlyph, useTopbarSlot } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { useOptionalUpgradeSheetActions } from "@/systems/account";
import { ComputerChip, findComputerById, toComputerView, useComputers } from "@/systems/computers";
import { OsShellContext, useOpenProjectFiles } from "@/systems/os";
import type { RemoteSessionHeaderControls } from "../components/session-remote-topbar-actions";
import {
  agentAvatarAppearance,
  agentInstanceAvatarState,
  alwaysOnMainInstance,
  useAgentInstances,
} from "@/systems/agent";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { PROFILE_SPRITE_URL } from "@/systems/profiles";
import {
  itemBindingSearch,
  USER_SCOPE_SELECTOR,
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
import type { SessionPayload } from "../types";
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

function useRemoteSessionTopbar(session: SessionPayload) {
  const shell = use(OsShellContext);
  const openProjectFiles = useOpenProjectFiles();
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const computerId = useCurrentComputerId();
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const remoteComputer = isRemote ? findComputerById(computers.computers, computerId) : undefined;
  if (!remoteComputer) return { controls: null, chip: null };

  const openSettingsSection = (section: "computers" | "account") => {
    void shell?.coordinator.userOpen({
      app: "settings",
      route: { pathname: `/settings/${section}`, search: {} },
    });
  };
  const controls: RemoteSessionHeaderControls = {
    computer: remoteComputer,
    disabled: remoteComputer.status === "offline" || remoteComputer.status === "needs_pro",
    onOpenTerminal: () => {
      const workspaceTarget = session.workspace_id || USER_SCOPE_SELECTOR;
      void shell?.coordinator.userOpen({
        app: "terminal",
        forceNewInstance: true,
        route: {
          pathname: "/terminal",
          search: {
            ...itemBindingSearch(workspaceTarget),
            computer: computerId,
            new: "1",
          },
        },
      });
    },
    onOpenFiles: () => {
      if (session.workspace_id) {
        openProjectFiles?.(session.workspace_id, computerId);
      }
    },
  };
  const chip = (
    <ComputerChip
      className="border-transparent bg-transparent hover:border-transparent"
      computer={toComputerView(remoteComputer)}
      onOpenDetails={shell ? () => openSettingsSection("computers") : undefined}
      onReconnect={remoteComputer.status === "offline" ? () => void computers.refetch() : undefined}
      onUpgrade={
        upgradeSheet
          ? () => upgradeSheet.openUpgradeSheet()
          : remoteComputer.status === "needs_pro" && shell
            ? () => openSettingsSection("account")
            : undefined
      }
    />
  );
  return { controls, chip };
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

/** Publish one header for the selected session. The board drawer has no list of its own. */
export function useSessionTopbarSlot(input: UseSessionTopbarSlotInput): void {
  const { session, linkedWork, worktreeBinding, origin } = input;
  const actions = sessionTopbarActions(input);
  const inWindow = useSessionWindowPresentation() === "window";
  const view = useSessionWindowViewState();
  const windowScopeId = useWorktreeScopeId();
  const layout = useSessionHeadLayout(inWindow && input.sidebarOpen);
  const computerId = useCurrentComputerId();
  const instance = alwaysOnMainInstance(useAgentInstances(computerId), session.id);
  const workspaces = useWorkspaces({ computerId });
  const workspaceNames = new Map((workspaces.data ?? []).map(row => [row.id, row.name]));
  const identity = workspaceBadgeIdentity(session.workspace_id ?? "", workspaceNames);
  const remote = useRemoteSessionTopbar(session);
  const remoteUnavailable = remote.controls?.disabled ?? false;
  const remotePending = isRemoteComputerId(computerId) && !remote.controls;
  const canControl =
    actions.lifecycleControllable &&
    !remotePending &&
    !remoteUnavailable &&
    (!remote.controls || remote.controls.computer.scopes.includes("sessions:operate"));
  const canReadFiles =
    sessionHasFileRoot(session.workspace_id) &&
    !remotePending &&
    (!remote.controls || remote.controls.computer.scopes.includes("files:read"));
  const worktreeBlocked = Boolean(
    worktreeBinding &&
    (!worktreeBinding.worktree || toWorktreeDisplayState(worktreeBinding.worktree) !== "ready")
  );
  const canReview = canReadFiles && !worktreeBlocked && !remoteUnavailable;
  const linkedList = useLinkedWorkList(input, canControl, canReview, workspaceNames);
  const displayTitle = useSessionDisplayTitle(session);
  const title = instance?.label ?? displayTitle;
  const glyphState = sessionBadgeSignal(sessionBadgeOf(session), sessionWaitingOn(session)).state;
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
  const { phone, compact, wide, roomy } = layout;
  const showOrigin = origin && !phone && (!connection || wide);
  const showComputer = remoteUnavailable || (roomy && !origin && !hasNotices);
  const hasWork =
    !instance && Boolean(linkedWork.count.total || (session.branch && session.pull_request_lookup));
  const inlineWork =
    hasWork && !phone && !worktreeBlocked && !remoteUnavailable && (!compact || !hasNotices);
  const work = hasWork ? (
    <SessionLinkedWorkStatus
      key={session.id}
      {...linkedList}
      lead={linkedWork.lead}
      count={linkedWork.count}
      onClippedChange={inlineWork ? linkedWork.setClipped : undefined}
      ownChip={ownChipActions(input, canReview)}
      ownFacts={sessionPullRequestFacts(session)}
    />
  ) : null;
  // The slot renders outside this window's runtime. Carry its own stream snapshot with the chip.
  const notices = (
    <>
      <SessionStatusLine session={session} move={move} movedTo={movedTo} showState={false} />
      {unrestricted && <SessionUnrestrictedBadge data-testid="session-topbar-unrestricted" />}
      {worktreeBinding && <SessionWorktreeBindingChip compact {...worktreeBinding} />}
      {input.transportChip && (
        <SessionTransportContext.Provider value={transport}>
          {input.transportChip}
        </SessionTransportContext.Provider>
      )}
      {showComputer && (!phone || remoteUnavailable) && remote.chip}
    </>
  );
  const detailsWork = !inlineWork || linkedWork.clipped ? work : null;
  const canStop =
    !instance &&
    canControl &&
    actions.showStopAction &&
    !movedTo &&
    (!move || move.phase === "after-turn") &&
    input.composerContextControl !== false;

  useTopbarSlot({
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
        spriteUrl={PROFILE_SPRITE_URL}
        state={agentInstanceAvatarState(instance)}
      />
    ) : (
      <StateGlyph size="sm" state={glyphState} />
    ),
    glyphPresentation: "state",
    crumb: title,
    context:
      showOrigin && origin ? (
        <SessionOriginPill compact origin={origin} onOpenSource={input.onOpenOriginSource} />
      ) : undefined,
    status:
      phone && hasNotices ? undefined : (
        <>
          {inlineWork && work}
          {notices}
        </>
      ),
    toolbar: phone && hasNotices ? notices : undefined,
    actionsDivider:
      !phone && !instance && Boolean(inlineWork || hasNotices || (showComputer && remote.chip)),
    actions: (
      <>
        {instance && <Pill size="sm">{instance.state === "paused" ? "Paused" : "Always-on"}</Pill>}
        {actions.showUnarchiveAction && canControl && !instance && !movedTo && (
          <SessionPrimaryAction {...input} {...actions} showStopAction={false} />
        )}
        {input.panelsControl}
        <SessionActionsMenu
          key={session.id + (canStop ? "-active" : "-inactive")}
          triggerRef={layout.triggerRef}
          input={input}
          title={title}
          project={identity.name}
          agent={instance?.label ?? linkedList.agentLabel}
          computerId={computerId}
          computer={remote.chip ?? (isRemoteComputerId(computerId) ? computerId : "This computer")}
          remote={remote.controls}
          instance={instance}
          canReadFiles={canReadFiles}
          worktreeBlocked={worktreeBlocked}
          transportBusy={Boolean(connection)}
          canStop={canStop}
          linkedWork={detailsWork}
          prNumber={
            detailsWork && !linkedWork.count.total ? session.pull_request?.number : undefined
          }
        />
      </>
    ),
  });
}
