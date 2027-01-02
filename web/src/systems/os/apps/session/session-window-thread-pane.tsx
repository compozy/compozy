import { SessionBrowserNeedsYouBanner } from "@/systems/session/components/session-browser-needs-you-banner";
import { SessionTerminalInputDock } from "@/systems/session/components/session-terminal-input-dock";
import type { RefObject } from "react";

import type { SessionComposerSubmitInterceptor } from "@/components/assistant-ui/session-composer";
import type { ComputerId } from "@/lib/computer-scope";
import {
  AlwaysOnEmptyChatContainer,
  SessionComposerAgentControl,
  SessionComposerMCP,
  SessionComposerMonitors,
  SessionComposerProcesses,
  SessionComposerSubagents,
  SessionContextControl,
  SessionEnvironmentControl,
  SessionMoveRequestDock,
  SessionReportJumpContext,
  SessionReportSendContext,
  SessionRewindContext,
  useSessionReportJump,
  type SessionCommandMenuCatalog,
  type SessionEnvironmentControlHandle,
  type SessionInspectorProps,
  type SessionPayload,
  type SessionRewindRequestHandler,
  type SessionWindowDrawerStore,
} from "@/systems/session";
import { requestSessionInspectorSection } from "@/systems/session/hooks/use-session-inspector-focus";
import { sessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";

import type { useSessionWindowDerivedSessions } from "./hooks/use-session-window-derived-sessions";
import type { useSessionWindowPage } from "./hooks/use-session-window-page";
import type { useSessionWindowReplacements } from "./hooks/use-session-window-replacements";
import { SessionThread } from "./session-thread-lazy";
import { SessionWindowTrailingBanners } from "./session-window-content-slots";
import { SessionWindowNotice } from "./session-window-notices";
import type { sessionWindowThreadAccess } from "./session-window-thread-access";

type SessionWindowPage = ReturnType<typeof useSessionWindowPage>["page"];
type SessionWindowDerive = ReturnType<typeof useSessionWindowDerivedSessions>["derive"];
type SessionWindowReplacements = ReturnType<typeof useSessionWindowReplacements>;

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

export interface SessionWindowThreadPaneProps {
  agentName: string;
  agentMessages: SessionWindowDrawerStore;
  sessionId: string;
  session: SessionPayload;
  workspaceId: string;
  workspaceName: string;
  sessionTitle: string;
  computerId: ComputerId;
  page: SessionWindowPage;
  derive: SessionWindowDerive;
  threadAccess: ReturnType<typeof sessionWindowThreadAccess>;
  environmentControl: RefObject<SessionEnvironmentControlHandle | null>;
  openSubagent: NonNullable<SessionInspectorProps["onOpenSubagent"]>;
  deadSession: SessionWindowReplacements["deadSession"];
  agentSwitch: SessionWindowReplacements["agentSwitch"];
  commandCatalog: SessionCommandMenuCatalog | undefined;
  submitInterceptor: SessionComposerSubmitInterceptor;
  requestRewind: SessionRewindRequestHandler | null;
  onCommandAction: (token: string) => boolean;
}

/** Main thread column inside `SessionWindowContent`: notices, transcript, composer, and banners. */
export function SessionWindowThreadPane({
  agentName,
  agentMessages,
  sessionId,
  session,
  workspaceId,
  workspaceName,
  sessionTitle,
  computerId,
  page,
  derive,
  threadAccess,
  environmentControl,
  openSubagent,
  deadSession,
  agentSwitch,
  commandCatalog,
  submitInterceptor,
  requestRewind,
  onCommandAction,
}: SessionWindowThreadPaneProps) {
  const {
    controls,
    inspector,
    sidebar,
    sessionContext,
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
  const jumpToReport = useSessionReportJump({ workspaceId, sessionId, computerId });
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
          readOnly={threadAccess.readOnly}
          session={session}
          sessionId={sessionId}
        />
      )}
      <SessionReportSendContext value={successorId ? null : onSendPrompt}>
        <SessionReportJumpContext value={jumpToReport}>
          <SessionRewindContext value={requestRewind}>
            <SessionThread
              {...threadAccess}
              agentMessages={agentMessages}
              sessionId={sessionId}
              workspaceId={workspaceId}
              agentName={agentName}
              acpSessionId={session.runtime.acp_session_id}
              sessionState={session.state}
              failure={session.failure}
              statusSession={session}
              stopCompletionNote={controls.stopCompletionNote}
              stoppedTurnProfile={
                controls.showStoppedTurnChildren ? session.profile_name : undefined
              }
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
                <>
                  <SessionTerminalInputDock
                    key={`${computerId}:${sessionId}`}
                    computerId={computerId}
                    enabled={threadAccess.liveDataEnabled}
                    session={session}
                  />
                  {page.browser && (
                    <SessionBrowserNeedsYouBanner
                      key={page.browser.sessionId}
                      {...page.browser}
                      agentName={agentName}
                    />
                  )}
                  <SessionMoveRequestDock
                    agentName={agentName}
                    computerId={computerId}
                    openInThisWindow={sidebar.onSelectSession}
                    session={session}
                  />
                </>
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
              subagentControl={<SessionComposerSubagents session={session} onOpen={openSubagent} />}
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
              commandCatalog={commandCatalog}
              commandCatalogStatus={commandCatalogStatus}
              onCommandCatalogOpen={refreshCommandCatalog}
              onCommandAction={onCommandAction}
              submitInterceptor={submitInterceptor}
              promptImageCapability={promptImageCapability}
              promptEmbeddedContextCapability={promptEmbeddedContextCapability}
              subagentNavigation={{
                openSession: sidebar.openSession,
                // "and N more" lands on the inspector's Subagents section, as the chip does.
                showSubagents: () => requestSessionInspectorSection(sessionId, "subagents"),
              }}
              subagentOrigin={subagentOriginProps(
                derive.subagentOrigin,
                sidebar,
                workspaceId,
                computerId
              )}
            />
          </SessionRewindContext>
        </SessionReportJumpContext>
      </SessionReportSendContext>
      <SessionWindowTrailingBanners
        agentMove={page.agentMove}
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
