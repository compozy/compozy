import { useLocale } from "@compozy/i18n/react";
import { useRef } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  SessionClearContext,
  SessionDeriveHost,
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

import { closeQuestionsOverlayOnSeeTheTalk } from "./hooks/use-session-messages-drawer";
import { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import { useSessionWindowPage } from "./hooks/use-session-window-page";
import { useSessionWindowReplacements } from "./hooks/use-session-window-replacements";
import { SessionMessagesDrawer } from "./session-messages-drawer";
import { SessionSideDrawer } from "./session-side-drawer";
import { SessionSubagentDrawer } from "./session-subagent-drawer";
import { SessionWindowCompanionSlot, SessionWindowDialogs } from "./session-window-content-slots";
import { SessionWindowRailLayout, SessionWindowSidebarRail } from "./session-window-rail";
import {
  SessionWindowRightRegion,
  type SessionWindowInspectorInput,
} from "./session-window-right-panel";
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

function buildSessionInspectorProps({
  session,
  liveDataEnabled,
  page,
  onOpenSubagent,
  onOpenSession,
}: {
  session: SessionPayload;
  liveDataEnabled: boolean;
  page: ReturnType<typeof useSessionWindowPage>["page"];
  onOpenSubagent: NonNullable<SessionInspectorProps["onOpenSubagent"]>;
  onOpenSession: NonNullable<SessionInspectorProps["onOpenSession"]>;
}): SessionWindowInspectorInput {
  return {
    activitySource: {
      session,
      running: page.controls.isSessionRunning,
      live: liveDataEnabled,
      queued: page.controls.queuedPrompts.length,
      goal: page.activityGoal,
    },
    context: page.sessionContext.context,
    session,
    commands: page.sessionCommandCatalog,
    commandsLoading: page.sessionCommandCatalogLoading,
    onOpenSubagent,
    onOpenSession,
    turns: page.sessionUsageTurns.data,
    turnsUnavailable: page.sessionUsageTurns.isError,
    turnsLoading: page.sessionUsageTurns.isLoading,
    usage: page.inspectorUsage,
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
  const locale = useLocale();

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
    companion,
    sidebar,
    clearDialog,
    activityGoal,
    commandCatalog,
    successorId,
    alwaysOnMain,
    alwaysOnInstance,
    alwaysOnMainKnown,
    alwaysOnInstanceKnown,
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
  const effectiveCommandCatalog = withRewindCommandCatalog(commandCatalog, rewind.eligible, locale);
  const panelLinks = sessionPanelLinks(sidebar.openSession, workspaceId, computerId);
  const sessionTitle = session.name ?? sessionId;
  const workspaceName = session.workspace_path ?? workspaceId;
  const showCompanion = Boolean(alwaysOnInstance || (session.instance_id && alwaysOnInstanceKnown));
  const companionReadOnly = Boolean(
    threadAccess.readOnly || remoteOfflineComputerName || remoteEntitlementPausedComputerName
  );

  return (
    <SessionDeriveHost
      host={derive.deriveHost}
      openInNewWindow={derive.openInNewWindow}
      openInThisWindow={sidebar.onSelectSession}
      openReplacement={(child, source) => {
        if (sessionRowKeyFor(source) === sessionRowKeyFor(session)) sidebar.onSelectSession(child);
        else derive.openReplacement(child, source);
      }}
      paletteSession={focused && !isRemoteComputerId(computerId) ? session : null}
      paletteMoveSession={focused ? session : null}
    >
      <SessionOriginContext value={derive.originContext}>
        <SessionClearContext
          value={{ sessionId, canClear: controls.canClear, request: clearDialog.openDialog }}
        >
          <div
            className="flex min-h-0 min-w-0 flex-1 overflow-hidden"
            onClick={event => closeQuestionsOverlayOnSeeTheTalk(event, sessionId, sideChat.store)}
          >
            <SessionSubagentDrawer openSession={sidebar.openSession} store={sideChat.store}>
              <SessionSideDrawer
                chat={sideChat}
                openSession={sidebar.openSession}
                readOnly={threadAccess.readOnly}
                session={session}
                workspaceId={workspaceId}
              >
                <SessionMessagesDrawer
                  agentName={agentName}
                  openSession={sidebar.openSession}
                  readOnly={threadAccess.readOnly}
                  sessionId={sessionId}
                  store={sideChat.store}
                >
                  <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
                    <SessionPanelLinksContext value={panelLinks}>
                      <SessionWindowRightRegion
                        companion={companion}
                        companionPanel={
                          showCompanion ? (
                            <SessionWindowCompanionSlot
                              agentName={agentName}
                              alwaysOnInstance={alwaysOnInstance}
                              alwaysOnInstanceKnown={alwaysOnInstanceKnown}
                              computerId={computerId}
                              onClose={companion?.close}
                              readOnly={companionReadOnly}
                              session={session}
                            />
                          ) : null
                        }
                        focused={focused}
                        sessionId={sessionId}
                        workspaceId={workspaceId}
                        review={review}
                        inspector={inspector}
                        extensionPanel={panels.extensionPanel}
                        inspectorProps={buildSessionInspectorProps({
                          session,
                          liveDataEnabled,
                          page,
                          onOpenSubagent: openSubagent,
                          onOpenSession: sidebar.openSession,
                        })}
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
                            agentMessages={sideChat.store}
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
                            sessionTitle={sessionTitle}
                            submitInterceptor={submitInterceptor}
                            threadAccess={threadAccess}
                            workspaceId={workspaceId}
                            workspaceName={workspaceName}
                          />
                        </SessionWindowRailLayout>
                      </SessionWindowRightRegion>
                    </SessionPanelLinksContext>
                    <SessionWindowDialogs
                      focused={focused}
                      page={page}
                      session={session}
                      sessionId={sessionId}
                      workspaceId={workspaceId}
                      workspaceName={workspaceName}
                    />
                    {rewind.dialogs}
                  </div>
                </SessionMessagesDrawer>
              </SessionSideDrawer>
            </SessionSubagentDrawer>
          </div>
        </SessionClearContext>
      </SessionOriginContext>
    </SessionDeriveHost>
  );
}
