import { use } from "react";
import { AgentAvatar, StateGlyph, useTopbarSlot } from "@compozy/ui";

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
  type AgentInstancePayload,
} from "@/systems/agent";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { PROFILE_SPRITE_URL } from "@/systems/profiles";
import {
  itemBindingSearch,
  USER_SCOPE_SELECTOR,
  WorkspaceBadge,
  useWorkspaces,
  workspaceBadgeIdentity,
} from "@/systems/workspace";

import {
  SessionLinkedWorkStatus,
  type SessionLinkedWorkListProps,
  type SessionLinkedWorkStatusProps,
} from "../components/session-linked-work/session-linked-work-header";
import { SessionPanelToggle } from "../components/session-panel-toggle";

import { useSessionDisplayTitle } from "./use-session-display-title";
import {
  alwaysOnMainActions,
  sessionActions,
  sessionTopbarActions,
  type UseSessionTopbarSlotInput,
} from "./session-topbar-actions";
import { sessionBadgeOf, sessionBadgeSignal } from "../lib/session-badge";
import { isOwnBranch } from "../lib/session-linked-work";
import { sessionPullRequestFacts, sessionWaitingOn } from "../lib/session-pull-request";
import { requestSessionLinkDialog } from "./use-session-link-dialog";
import { requestSessionReviewChanges } from "./use-session-review-panel-state";
import { sessionHasFileRoot } from "../lib/session-file-root";
import type { SessionPayload } from "../types";
import { SessionMoveStatusLine } from "../components/session-move-status-line";
import { SessionWorktreeBindingChip } from "../components/session-worktree-binding-chip";
import { SessionTransportContext } from "../lib/session-transcript-thread-context-value";
import { useSessionTransportState } from "./use-session-transcript-thread-messages";
import { SessionUnrestrictedBadge } from "../components/session-unrestricted-badge";
import { SessionWindowViewControls } from "../components/session-board/session-window-view-controls";
import { useSessionWindowViewState } from "./use-session-window-view-state";
import { useSessionWindowPresentation } from "./use-session-window-presentation";
import { sessionIsUnrestricted } from "../lib/session-unrestricted";

/** The linked work list's props: what it shows, where the session runs, what a row can do. */
function useLinkedWorkList(
  input: UseSessionTopbarSlotInput,
  controllable: boolean,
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
      ...(sessionHasFileRoot(session.workspace_id)
        ? {
            onReviewChanges: () => requestSessionReviewChanges(session.id, { scope: "branch" }),
          }
        : {}),
    },
  };
}

/** The delivery actions a chip carries for the session's own branch. */
function ownChipActions({
  session,
  pullRequestExit,
  pullRequestRefresh,
}: UseSessionTopbarSlotInput): SessionLinkedWorkStatusProps["ownChip"] {
  return {
    // The session's own branch diff (US-007.AC-8): Branch scope, absent in user scope.
    onReviewChanges: sessionHasFileRoot(session.workspace_id)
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

function sessionTopbarStatus({
  input,
  instance,
  linkedList,
  remoteChip,
  transport,
}: {
  input: UseSessionTopbarSlotInput;
  instance: AgentInstancePayload | undefined;
  linkedList: SessionLinkedWorkListProps;
  remoteChip: React.ReactNode;
  transport: ReturnType<typeof useSessionTransportState>;
}) {
  const { session, linkedWork, worktreeBinding, transportChip } = input;
  return (
    <span className="flex min-w-0 items-center gap-2">
      {/* Keyed by session: the head outlives a session switch, and an open list must not. */}
      {instance ? null : (
        <SessionLinkedWorkStatus
          key={session.id}
          {...linkedList}
          lead={linkedWork.lead}
          count={linkedWork.count}
          onClippedChange={linkedWork.setClipped}
          ownChip={ownChipActions(input)}
          ownFacts={sessionPullRequestFacts(session)}
        />
      )}
      <SessionMoveStatusLine
        onOpenOriginSource={input.onOpenOriginSource}
        origin={input.origin}
        session={session}
        showState={false}
      />
      {remoteChip}
      {sessionIsUnrestricted(session) ? (
        <SessionUnrestrictedBadge data-testid="session-topbar-unrestricted" />
      ) : null}
      {/* OQ7, revised: the PR chip menu carries the next exit action; the binding
          chip opens the full worktree context, and the split exit control stays there. */}
      {worktreeBinding ? (
        <SessionWorktreeBindingChip
          onOpenContext={worktreeBinding.onOpenContext}
          onResolve={worktreeBinding.onResolve}
          worktree={worktreeBinding.worktree}
          worktreeId={worktreeBinding.worktreeId}
        />
      ) : null}
      {transportChip ? (
        <SessionTransportContext.Provider value={transport}>
          {transportChip}
        </SessionTransportContext.Provider>
      ) : null}
    </span>
  );
}

/** Publishes lifecycle actions into the owning session window's topbar. */
export function useSessionTopbarSlot(input: UseSessionTopbarSlotInput): void {
  const { session } = input;
  const actions = sessionTopbarActions(input);
  const view = useSessionWindowViewState();
  const windowScopeId = useWorktreeScopeId();
  // Over the board the drawer owns its chrome: no rail to toggle, and the board is the view.
  const inWindow = useSessionWindowPresentation() === "window";
  // The slot consumer (the OS head) renders outside this window's session
  // runtime provider, so a node that reads the transport — the chip — would
  // see the default live snapshot there. The publisher runs inside the
  // provider: it carries the window's own snapshot with the node, per window,
  // no second stream (task_06 VC-01..05).
  const transport = useSessionTransportState();
  const glyphState = sessionBadgeSignal(sessionBadgeOf(session), sessionWaitingOn(session)).state;

  // A main session is the agent's own conversation, so the agent names it. It accumulates linked
  // work indefinitely, so its head carries no linked chip (#1303).
  const computerId = useCurrentComputerId();
  const instance = alwaysOnMainInstance(useAgentInstances(computerId), session.id);
  const workspaces = useWorkspaces({ computerId });
  const workspaceNames = new Map((workspaces.data ?? []).map(row => [row.id, row.name]));
  const linkedList = useLinkedWorkList(input, actions.lifecycleControllable, workspaceNames);
  const remote = useRemoteSessionTopbar(session);
  const title = useSessionDisplayTitle(session);

  useTopbarSlot({
    // The sessions list toggle leads every session head, open or closed (#1487); the board drawer
    // has no rail to toggle.
    start: inWindow ? (
      <SessionPanelToggle
        panel="sidebar"
        open={input.sidebarOpen}
        onToggle={input.onSidebarToggle}
      />
    ) : undefined,
    leading: inWindow ? (
      <WorkspaceBadge
        identity={workspaceBadgeIdentity(session.workspace_id ?? "", workspaceNames)}
        variant="chrome"
      />
    ) : undefined,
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
    crumb: instance?.label ?? title,
    status: sessionTopbarStatus({
      input,
      instance,
      linkedList,
      remoteChip: remote.chip,
      transport,
    }),
    // The run verbs lead; the Changes toggle trails as a quiet icon.
    actions: instance
      ? alwaysOnMainActions(input, instance, computerId)
      : sessionActions(input, actions, linkedList, remote.controls),
    actionsDivider: !instance,
    // Per-session verbs live in the session list row menus; the head keeps only the view toggle.
    overflow: inWindow ? (
      <SessionWindowViewControls
        onValueChange={view.setView}
        value={view.view}
        windowScopeId={windowScopeId}
      />
    ) : undefined,
  });
}
