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
import { useRef, type RefObject } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { SessionThread } from "./session-thread-lazy";
import { SessionWindowNotice } from "./session-window-notices";
import {
  SessionWindowRightRegion,
  type SessionWindowInspectorInput,
} from "./session-window-right-panel";
import {
  SessionWindowCompanionSlot,
  SessionWindowDialogs,
  SessionWindowTrailingBanners,
} from "./session-window-content-slots";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { SessionWindowRailLayout, SessionWindowSidebarRail } from "./session-window-rail";
import { sessionWindowThreadAccess } from "./session-window-thread-access";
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
  AlwaysOnEmptyChatContainer,
  SessionEnvironmentControl,
  type SessionEnvironmentControlHandle,
  SessionComposerAgentControl,
  SessionClearContext,
  SessionDeriveHost,
  SessionMoveRequestDock,
  SessionOriginContext,
  SessionReportSendContext,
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

function buildSessionInspectorProps({
  session,
  liveDataEnabled,
  page,
  onOpenSubagent,
}: {
  session: SessionPayload;
  liveDataEnabled: boolean;
  page: ReturnType<typeof useSessionWindowPage>["page"];
  onOpenSubagent: NonNullable<SessionInspectorProps["onOpenSubagent"]>;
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
    turns: page.sessionUsageTurns.data,
    turnsUnavailable: page.sessionUsageTurns.isError,
    turnsLoading: page.sessionUsageTurns.isLoading,
    usage: page.inspectorUsage,
  };
}

function SessionWindowThreadColumn({
  agentName,
  sessionId,
  session,
  workspaceId,
  workspaceName,
  sessionTitle,
  computerId,
  page,
  derive,
  sideChat,
  deadSession,
  agentSwitch,
  submitInterceptor,
  threadAccess,
  openSubagent,
  environmentControl,
}: {
  agentName: string;
  sessionId: string;
  session: SessionPayload;
  workspaceId: string;
  workspaceName: string;
  sessionTitle: string;
  computerId: ReturnType<typeof useSessionWindowPage>["computerId"];
  page: ReturnType<typeof useSessionWindowPage>["page"];
  derive: ReturnType<typeof useSessionWindowDerivedSessions>["derive"];
  sideChat: ReturnType<typeof useSessionWindowDerivedSessions>["sideChat"];
  deadSession: ReturnType<typeof useSessionWindowReplacements>["deadSession"];
  agentSwitch: ReturnType<typeof useSessionWindowReplacements>["agentSwitch"];
  submitInterceptor: ReturnType<typeof useSessionWindowReplacements>["submitInterceptor"];
  threadAccess: ReturnType<typeof sessionWindowThreadAccess>;
  openSubagent: ReturnType<typeof subagentOpener>;
  environmentControl: RefObject<SessionEnvironmentControlHandle | null>;
}) {
  const {
    controls,
    inspector,
    sidebar,
    sessionContext,
    commandCatalog,
    commandCatalogStatus,
    refreshCommandCatalog,
    promptRuntimeSnapshot,
    worktreeBinding,
    onSendPrompt,
    successorId,
    alwaysOnMain,
    alwaysOnInstance,
    remoteOfflineComputerName,
    remoteEntitlementPausedComputerName,
  } = page;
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
  const renderEmptyState = alwaysOnMain
    ? ({ prefillPrompt }: { prefillPrompt: (text: string) => void }) => (
        <AlwaysOnEmptyChatContainer
          agentName={agentName}
          instance={alwaysOnInstance}
          onSelectPrompt={prefillPrompt}
          readOnly={threadAccess.readOnly}
          session={session}
          workspaceId={workspaceId}
        />
      )
    : undefined;

  return (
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
          renderEmptyState={renderEmptyState}
          moveDock={
            <SessionMoveRequestDock
              agentName={agentName}
              computerId={computerId}
              openInThisWindow={sidebar.onSelectSession}
              session={session}
            />
          }
          contextControl={
            alwaysOnMain ? undefined : (
              <SessionContextControl
                context={sessionContext.context}
                open={inspector.open}
                onToggle={inspector.toggle}
              />
            )
          }
          mcpControl={<SessionComposerMCP session={session} />}
          subagentControl={<SessionComposerSubagents session={session} onOpen={openSubagent} />}
          monitorControl={<SessionComposerMonitors session={session} />}
          processControl={<SessionComposerProcesses session={session} />}
          runtimeControl={
            <SessionComposerAgentControl agentSwitch={agentSwitch} canPrompt={controls.canPrompt} />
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
          commandCatalog={commandCatalog}
          commandCatalogStatus={commandCatalogStatus}
          onCommandCatalogOpen={refreshCommandCatalog}
          onCommandAction={token => {
            if (token !== "/worktree") return sideChat.onCommandAction(token);
            environmentControl.current?.openFork();
            return true;
          }}
          submitInterceptor={submitInterceptor}
          promptImageCapability={promptImageCapability}
          promptEmbeddedContextCapability={promptEmbeddedContextCapability}
          subagentNavigation={{
            openSession: sidebar.openSession,
            showSubagents: () => requestSessionInspectorSection(sessionId, "subagents"),
          }}
          subagentOrigin={subagentOriginProps(
            derive.subagentOrigin,
            sidebar,
            workspaceId,
            computerId
          )}
        />
      </SessionReportSendContext>
      <SessionWindowTrailingBanners
        computerId={computerId}
        derive={derive}
        remoteEntitlementPausedComputerName={remoteEntitlementPausedComputerName}
        remoteOfflineComputerName={remoteOfflineComputerName}
        session={session}
        sidebar={sidebar}
        successorId={successorId}
      />
    </div>
  );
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
    companion,
    sidebar,
    clearDialog,
    successorId,
    alwaysOnMain,
    alwaysOnInstance,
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
  const { deadSession, agentSwitch, submitInterceptor } = useSessionWindowReplacements({
    session,
    sessionId,
    workspaceId,
    computerId,
    alwaysOnMain: alwaysOnMainKnown ? alwaysOnMain : null,
    alwaysOnMainReadFailed,
    sideChatInterceptor: commandInterceptor,
    openInThisWindow: sidebar.onSelectSession,
  });
  const panelLinks = sessionPanelLinks(sidebar.openSession, workspaceId, computerId);
  const sessionTitle = session.name ?? sessionId;
  const workspaceName = session.workspace_path ?? workspaceId;
  const showCompanion = Boolean(alwaysOnInstance || (session.instance_id && alwaysOnMainKnown));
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
          <SessionSubagentDrawer openSession={sidebar.openSession} store={sideChat.store}>
            <SessionSideDrawer chat={sideChat} session={session} workspaceId={workspaceId}>
              <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
                <SessionPanelLinksContext value={panelLinks}>
                  <SessionWindowRightRegion
                    companion={companion}
                    companionPanel={
                      showCompanion ? (
                        <SessionWindowCompanionSlot
                          agentName={agentName}
                          alwaysOnInstance={alwaysOnInstance}
                          alwaysOnMainKnown={alwaysOnMainKnown}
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
                      <SessionWindowThreadColumn
                        agentName={agentName}
                        agentSwitch={agentSwitch}
                        computerId={computerId}
                        deadSession={deadSession}
                        derive={derive}
                        environmentControl={environmentControl}
                        openSubagent={openSubagent}
                        page={page}
                        session={session}
                        sessionId={sessionId}
                        sessionTitle={sessionTitle}
                        sideChat={sideChat}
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
              </div>
            </SessionSideDrawer>
          </SessionSubagentDrawer>
        </SessionClearContext>
      </SessionOriginContext>
    </SessionDeriveHost>
  );
}
