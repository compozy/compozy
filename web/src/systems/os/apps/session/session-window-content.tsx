import { useRef } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  SessionClearContext,
  SessionDeriveHost,
  SessionLinkDialogHost,
  SessionOriginContext,
  subagentNavigationTarget,
  useSessionWindowRewind,
  withRewindCommandCatalog,
  type SessionEnvironmentControlHandle,
  type SessionInspectorProps,
  type SessionPayload,
} from "@/systems/session";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { SessionPanelLinksContext } from "@/systems/session-panels";

import { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import { useSessionWindowPage } from "./hooks/use-session-window-page";
import { useSessionWindowReplacements } from "./hooks/use-session-window-replacements";
import { SessionPullRequestExitSurface } from "./session-pull-request-exit-surface";
import { SessionSideDrawer } from "./session-side-drawer";
import { SessionSubagentDrawer } from "./session-subagent-drawer";
import { SessionWindowRailLayout, SessionWindowSidebarRail } from "./session-window-rail";
import { SessionWindowRightRegion } from "./session-window-right-panel";
import { SessionWindowClearDialog, SessionWindowRowDialogs } from "./session-window-row-dialogs";
import { sessionWindowThreadAccess } from "./session-window-thread-access";
import { SessionWindowThreadPane } from "./session-window-thread-pane";
import type { useSessionWindowController } from "./use-session-window-controller";

/** Drill-in from a subagent row (S1 rule): this window, or a new one with ⌘/Ctrl. */
function subagentOpener(
  openSession: ReturnType<typeof useSessionWindowController>["sidebar"]["openSession"],
  workspaceId: string,
  computerId: ComputerId
): NonNullable<SessionInspectorProps["onOpenSubagent"]> {
  return (subagent, options) => {
    const target = subagentNavigationTarget(subagent, workspaceId, computerId);
    if (target) openSession(target, options);
  };
}

function sessionPanelLinks(
  openSession: ReturnType<typeof useSessionWindowController>["sidebar"]["openSession"],
  workspaceId: string,
  computerId: string
) {
  return {
    onOpenSession: (id: string) =>
      openSession(
        {
          sessionId: id,
          agentName: "",
          workspaceId,
          ...(isRemoteComputerId(computerId) ? { computerId } : {}),
        },
        { newWindow: false }
      ),
  };
}

/** Compose the active session window and the sidebar-owned single or batch lifecycle dialogs. */
export function SessionWindowContent({
  windowId,
  agentName,
  sessionId,
  session,
  workspaceId,
  liveDataEnabled,
  focused = false,
}: {
  windowId: string;
  agentName: string;
  sessionId: string;
  session: SessionPayload;
  workspaceId: string;
  liveDataEnabled: boolean;
  focused?: boolean;
}) {
  const {
    derive,
    sideChat,
    submitInterceptor: commandInterceptor,
  } = useSessionWindowDerivedSessions({ windowId, session, workspaceId, agentName });
  const { computerId, panels, page } = useSessionWindowPage({
    windowId,
    sessionId,
    session,
    workspaceId,
    liveDataEnabled,
    derive,
    sideChat,
  });
  const {
    controls,
    inspector,
    review,
    sidebar,
    sessionContext,
    sessionUsageTurns,
    activityGoal,
    inspectorUsage,
    clearDialog,
    commandCatalog,
    sessionCommandCatalog,
    sessionCommandCatalogLoading,
    pullRequestExitSurface,
    successorId,
    alwaysOnMain,
    alwaysOnMainKnown,
    alwaysOnMainReadFailed,
    remoteOfflineComputerName,
    remoteEntitlementPausedComputerName,
  } = page;
  const threadAccess = sessionWindowThreadAccess({
    session,
    liveDataEnabled,
    successorId,
    offlineComputerName: remoteOfflineComputerName,
    entitlementPausedComputerName: remoteEntitlementPausedComputerName,
    canPrompt: controls.canPrompt,
  });
  const environmentControl = useRef<SessionEnvironmentControlHandle>(null);
  const openSubagent = subagentOpener(sidebar.openSession, workspaceId, computerId);
  const {
    deadSession,
    agentSwitch,
    submitInterceptor: baseSubmitInterceptor,
  } = useSessionWindowReplacements({
    session,
    sessionId,
    workspaceId,
    computerId,
    alwaysOnMain: alwaysOnMainKnown ? alwaysOnMain : null,
    alwaysOnMainReadFailed,
    sideChatInterceptor: commandInterceptor,
    openInThisWindow: sidebar.onSelectSession,
  });
  const rewind = useSessionWindowRewind({
    windowId,
    session,
    workspaceId,
    focused,
    hasLiveGoal: activityGoal?.live === true,
    readOnly: threadAccess.readOnly,
  });
  const submitInterceptor = {
    claims: (text: string) =>
      rewind.submitInterceptor.claims(text) || baseSubmitInterceptor.claims(text),
    submit: (input: Parameters<typeof baseSubmitInterceptor.submit>[0]) =>
      rewind.submitInterceptor.claims(input.text)
        ? rewind.submitInterceptor.submit(input)
        : baseSubmitInterceptor.submit(input),
  };
  const effectiveCommandCatalog = withRewindCommandCatalog(commandCatalog, rewind.eligible);
  const panelLinks = sessionPanelLinks(sidebar.openSession, workspaceId, computerId);
  const workspaceName = session.workspace_path ?? workspaceId;

  return (
    <SessionDeriveHost
      host={derive.deriveHost}
      openInNewWindow={derive.openInNewWindow}
      openInThisWindow={sidebar.onSelectSession}
      openReplacement={(child, source) => {
        if (sessionRowKeyFor(source) === sessionRowKeyFor(session)) sidebar.onSelectSession(child);
        else derive.openReplacement(child, source);
      }}
      // Like Fork, the palette's same-setup session starts on this computer only.
      paletteSession={focused && !isRemoteComputerId(computerId) ? session : null}
      paletteMoveSession={focused ? session : null}
    >
      <SessionOriginContext value={derive.originContext}>
        <SessionClearContext
          value={{ sessionId, canClear: controls.canClear, request: clearDialog.openDialog }}
        >
          <SessionSubagentDrawer openSession={sidebar.openSession} store={sideChat.store}>
            <SessionSideDrawer chat={sideChat} session={session} workspaceId={workspaceId}>
              <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
                <SessionPanelLinksContext value={panelLinks}>
                  <SessionWindowRightRegion
                    focused={focused}
                    sessionId={sessionId}
                    workspaceId={workspaceId}
                    review={review}
                    inspector={inspector}
                    extensionPanel={panels.extensionPanel}
                    inspectorProps={{
                      activitySource: {
                        session,
                        running: controls.isSessionRunning,
                        live: liveDataEnabled,
                        queued: controls.queuedPrompts.length,
                        goal: activityGoal,
                      },
                      context: sessionContext.context,
                      session,
                      commands: sessionCommandCatalog,
                      commandsLoading: sessionCommandCatalogLoading,
                      onOpenSubagent: openSubagent,
                      turns: sessionUsageTurns.data,
                      turnsUnavailable: sessionUsageTurns.isError,
                      turnsLoading: sessionUsageTurns.isLoading,
                      usage: inspectorUsage,
                    }}
                  >
                    <SessionWindowRailLayout
                      sidebar={
                        <SessionWindowSidebarRail
                          windowId={windowId}
                          sidebar={sidebar}
                          currentSessionId={sessionRowKeyFor({ id: sessionId, computerId })}
                          revealedSession={session}
                        />
                      }
                    >
                      <SessionWindowThreadPane
                        agentName={agentName}
                        agentSwitch={agentSwitch}
                        commandCatalog={effectiveCommandCatalog}
                        computerId={computerId}
                        deadSession={deadSession}
                        derive={derive}
                        environmentControl={environmentControl}
                        onCommandAction={token => {
                          if (token === "/rewind") return rewind.onCommandAction(token);
                          if (token !== "/worktree") return sideChat.onCommandAction(token);
                          environmentControl.current?.openFork();
                          return true;
                        }}
                        openSubagent={openSubagent}
                        page={page}
                        requestRewind={rewind.requestRewind}
                        session={session}
                        sessionId={sessionId}
                        submitInterceptor={submitInterceptor}
                        threadAccess={threadAccess}
                        workspaceId={workspaceId}
                      />
                    </SessionWindowRailLayout>
                  </SessionWindowRightRegion>
                </SessionPanelLinksContext>
                <SessionPullRequestExitSurface model={pullRequestExitSurface} />
                <SessionLinkDialogHost
                  focused={focused}
                  profile={session.profile_name}
                  sessionId={sessionId}
                  workspaceId={workspaceId}
                  workspaceName={workspaceName}
                />
                <SessionWindowRowDialogs sidebar={sidebar} />
                <SessionWindowClearDialog clearDialog={clearDialog} controls={controls} />
                {rewind.dialogs}
              </div>
            </SessionSideDrawer>
          </SessionSubagentDrawer>
        </SessionClearContext>
      </SessionOriginContext>
    </SessionDeriveHost>
  );
}
