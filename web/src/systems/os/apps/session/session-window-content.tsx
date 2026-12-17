import { SessionSideDrawer } from "./session-side-drawer";
import { SessionSubagentDrawer } from "./session-subagent-drawer";
import {
  SessionComposerMCP,
  SessionComposerMonitors,
  SessionComposerProcesses,
  SessionComposerSubagents,
  SessionContextControl,
  subagentNavigationTarget,
  type SessionInspectorProps,
} from "@/systems/session";
import { useRef } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { SessionThread } from "./session-thread-lazy";
import { SessionRemoteComposerBanner, SessionWindowNotice } from "./session-window-notices";
import { SessionWindowRightRegion } from "./session-window-right-panel";
import { SessionPullRequestExitSurface } from "./session-pull-request-exit-surface";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { SessionWindowRailLayout, SessionWindowSidebarRail } from "./session-window-rail";
import { sessionWindowThreadAccess } from "./session-window-thread-access";
import { SessionWindowClearDialog, SessionWindowRowDialogs } from "./session-window-row-dialogs";
import type { useSessionWindowController } from "./use-session-window-controller";
import { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import { useSessionWindowReplacements } from "./hooks/use-session-window-replacements";
import { useSessionWindowPage } from "./hooks/use-session-window-page";
import { SessionPanelLinksContext } from "@/systems/session-panels";
import type { useSessionWindowDerive } from "./use-session-window-derive";
import { sessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";
import { requestSessionInspectorSection } from "@/systems/session/hooks/use-session-inspector-focus";
import {
  type SessionPayload,
  SessionEnvironmentControl,
  type SessionEnvironmentControlHandle,
  SessionComposerAgentControl,
  SessionClearContext,
  SessionDeriveHost,
  SessionLinkDialogHost,
  SessionMoveComposerSlot,
  SessionMoveRequestDock,
  SessionOriginContext,
  SessionReportSendContext,
  SessionRewindContext,
  SupersededNotice,
  useSessionWindowRewind,
  withRewindCommandCatalog,
} from "@/systems/session";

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

type SessionWindowPage = ReturnType<typeof useSessionWindowController>;
type SessionWindowDerive = ReturnType<typeof useSessionWindowDerive>;

/** The parent a subagent session links back to, reached in this window. */
function subagentOriginProps(
  origin: SessionWindowDerive["subagentOrigin"],
  sidebar: SessionWindowPage["sidebar"],
  workspaceId: string,
  computerId: ComputerId
) {
  if (!origin) return origin;
  const parent = origin.parent ?? null;
  return {
    parent,
    onOpenParent: parent
      ? () =>
          sidebar.openSession(
            { sessionId: parent.id, agentName: parent.agentName, workspaceId, computerId },
            { newWindow: false }
          )
      : undefined,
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
    commandCatalogStatus,
    sessionCommandCatalog,
    sessionCommandCatalogLoading,
    refreshCommandCatalog,
    promptRuntimeSnapshot,
    worktreeBinding,
    pullRequestExitSurface,
    onSendPrompt,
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
  const promptImageCapability = sessionPromptCapability(
    session,
    "prompt_image",
    promptRuntimeSnapshot
  );
  const promptEmbeddedContextCapability = sessionPromptCapability(
    session,
    "prompt_embedded_context",
    promptRuntimeSnapshot
  );
  const openSubagent = subagentOpener(sidebar.openSession, workspaceId, computerId);
  const { deadSession, agentSwitch, submitInterceptor: baseSubmitInterceptor } =
    useSessionWindowReplacements({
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
  const sessionTitle = session.name ?? sessionId;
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
                      <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                        {session.replaced_by_session_id ? null : (
                          <SessionWindowNotice
                            agentName={agentName}
                            controls={controls}
                            isForking={deadSession.isForking}
                            onFork={deadSession.fork}
                            session={session}
                            sessionId={sessionId}
                          />
                        )}
                        <SessionReportSendContext value={successorId ? null : onSendPrompt}>
                          <SessionRewindContext value={rewind.requestRewind}>
                            <SessionThread
                              {...threadAccess}
                              sessionId={sessionId}
                              workspaceId={workspaceId}
                              agentName={agentName}
                              acpSessionId={session.runtime.acp_session_id}
                              sessionState={session.state}
                              failure={session.failure}
                              statusSession={session}
                              stopCompletionNote={controls.stopCompletionNote}
                              onCancelPrompt={controls.handleCancelPrompt}
                              onQueuePrompt={controls.handleQueuePrompt}
                              onSteerPrompt={controls.handleSteerPrompt}
                              isBusyInputPending={controls.isBusyInputPending}
                              isSessionRunning={controls.isSessionRunning}
                              stopPhase={controls.stopPhase}
                              allowBusyInput={controls.allowBusyInput}
                              busyInputDefaultMode={controls.busyInputDefaultMode}
                              queuedPrompts={controls.queuedPrompts}
                              onRemoveQueuedPrompt={controls.handleRemoveQueuedPrompt}
                              onReplaceQueuedPrompt={controls.handleReplaceQueuedPrompt}
                              onSteerQueuedPrompt={controls.handleSteerQueuedPrompt}
                              onClearQueue={controls.handleClearQueue}
                              queueCap={controls.queueCap}
                              unconfirmedSends={controls.unconfirmedSends}
                              onRetryUnconfirmedSend={controls.handleRetryUnconfirmedSend}
                              onDiscardUnconfirmedSend={controls.handleDiscardUnconfirmedSend}
                              messageTrail={!alwaysOnMain}
                              moveDock={
                                <SessionMoveRequestDock
                                  agentName={agentName}
                                  computerId={computerId}
                                  openInThisWindow={sidebar.onSelectSession}
                                  session={session}
                                />
                              }
                              contextControl={
                                // The daemon rotates an always-on main when its context runs out and files a report.
                                alwaysOnMain ? undefined : (
                                  <SessionContextControl
                                    context={sessionContext.context}
                                    open={inspector.open}
                                    onToggle={inspector.toggle}
                                  />
                                )
                              }
                              mcpControl={<SessionComposerMCP session={session} />}
                              subagentControl={
                                <SessionComposerSubagents session={session} onOpen={openSubagent} />
                              }
                              monitorControl={<SessionComposerMonitors session={session} />}
                              processControl={<SessionComposerProcesses session={session} />}
                              runtimeControl={
                                <SessionComposerAgentControl
                                  agentSwitch={agentSwitch}
                                  canPrompt={controls.canPrompt}
                                />
                              }
                              environmentControl={
                                <SessionEnvironmentControl
                                  ref={environmentControl}
                                  binding={worktreeBinding}
                                  computerId={computerId}
                                  sessionId={sessionId}
                                  sessionTitle={sessionTitle}
                                  workspaceId={workspaceId}
                                  workspaceName={workspaceName}
                                />
                              }
                              commandCatalog={effectiveCommandCatalog}
                              commandCatalogStatus={commandCatalogStatus}
                              onCommandCatalogOpen={refreshCommandCatalog}
                              onCommandAction={token => {
                                if (token === "/rewind") return rewind.onCommandAction(token);
                                if (token !== "/worktree") return sideChat.onCommandAction(token);
                                environmentControl.current?.openFork();
                                return true;
                              }}
                              submitInterceptor={submitInterceptor}
                              promptImageCapability={promptImageCapability}
                              promptEmbeddedContextCapability={promptEmbeddedContextCapability}
                              subagentNavigation={{
                                openSession: sidebar.openSession,
                                // "and N more" lands on the inspector's Subagents section, as the chip does.
                                showSubagents: () =>
                                  requestSessionInspectorSection(sessionId, "subagents"),
                              }}
                              subagentOrigin={subagentOriginProps(
                                derive.subagentOrigin,
                                sidebar,
                                workspaceId,
                                computerId
                              )}
                            />
                          </SessionRewindContext>
                        </SessionReportSendContext>
                        <SessionMoveComposerSlot
                          computerId={computerId}
                          openInThisWindow={sidebar.onSelectSession}
                          session={session}
                        />
                        <SessionRemoteComposerBanner
                          entitlementPausedComputerName={remoteEntitlementPausedComputerName}
                          offlineComputerName={remoteOfflineComputerName}
                        />
                        {successorId ? (
                          <SupersededNotice
                            onOpenCurrent={() => {
                              if (session.replaced_by_session_id)
                                derive.onOpenOriginSource(successorId);
                              else sidebar.onSelectSession({ ...session, id: successorId });
                            }}
                          />
                        ) : null}
                      </div>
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
