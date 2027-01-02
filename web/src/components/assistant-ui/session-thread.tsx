import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_chat";
import { ThreadPrimitive, useAuiState } from "@assistant-ui/react";
import { useStore } from "@xstate/store-react";
import type { ReactNode } from "react";

import { useSessionBrowserComposer } from "@/systems/session/hooks/use-session-browser-composer";
import { SessionBrowserAnnotationRail } from "@/systems/session/components/session-browser-annotation-chip";
import { SessionGoalHeaderContainer } from "@/systems/session/components/goal/session-goal-header-container";
import { SessionCredentialDock } from "@/systems/session/components/session-credential-dock";
import { SessionGoalCommandFeedback } from "@/systems/session/components/goal/session-goal-command-feedback";

import { SessionComposer, type SessionComposerProps } from "./session-composer";
import { SessionComposerSync } from "./session-composer-sync";
import { SessionMessageEditContext } from "./session-message-edit-context";
import { useSessionMessageEdit } from "./hooks/use-session-message-edit";
import { SessionThreadDropPane } from "./session-thread-drop-pane";
import { SessionThreadLiveDataProvider } from "./session-thread-live-data-provider";
import { SessionThreadReadOnlyProvider } from "./session-thread-read-only-provider";
import { useSessionThreadState } from "./hooks/use-session-thread-state";
import { ThreadContentRail } from "./session-thread-content-rail";
import { SESSION_THREAD_CONTENT_INSET_DEFAULT } from "./session-thread-content-rail-constants";
import {
  SessionThreadStatusRow,
  type SessionThreadStatusSession,
} from "./session-thread-status-row";
import { ThreadViewport } from "./session-thread-viewport";
import { ThreadScrollStoreContext } from "./hooks/thread-scroll-context";
import { useAgentMessageIndex } from "./hooks/use-agent-message-index";
import { SteerProvenanceProvider } from "@/systems/session/lib/steer-provenance-context";
import { SessionTurnOutcomesProvider } from "@/systems/session/lib/session-turn-outcomes-context";
import { threadScrollLogic } from "./hooks/thread-scroll-store";
import { SessionSubagentBanner } from "./session-subagent-banner";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import type { SessionWindowDrawerStore } from "@/systems/session/contexts/session-window-drawer-store";
import { SessionSubagentsProvider } from "@/systems/session/contexts/session-subagents-provider";
import {
  SubagentNavigationContext,
  SubagentOriginContext,
  type SubagentNavigation,
  type SubagentOriginContextValue,
} from "@/systems/session/contexts/session-subagents-context-value";
import {
  RelayedWaitingMarker,
  SessionDecisionDock,
  SessionTerminalQuoteSlot,
  SessionTransportFailureNotice,
  useSessionTranscriptThreadMessages,
  SessionTransportHistoryResetNotice,
  useClarificationComposerAnswer,
  type SessionBusyInputHandler,
  type SessionFailurePayload,
  type SessionPayload,
  type SessionState,
} from "@/systems/session";

const EMPTY_QUEUED_PROMPTS: NonNullable<SessionComposerProps["queuedPrompts"]> = [];

function LoadedTransportFailureNotice() {
  const transcript = useSessionTranscriptThreadMessages();
  const hasLiveMessages = useAuiState(state => state.thread.messages.length > 0);
  return transcript.length > 0 || hasLiveMessages ? <SessionTransportFailureNotice /> : null;
}

interface SessionThreadProps extends Omit<
  SessionComposerProps,
  "onCancelPrompt" | "quoteSlot" | "sessionId"
> {
  /**
   * Absent in read-only mode, where the composer that owns cancellation is not
   * rendered — there is no run this surface could cancel.
   */
  onCancelPrompt?: SessionComposerProps["onCancelPrompt"];
  sessionId: string;
  agentName: string;
  workspaceId?: string;
  acpSessionId?: string;
  sessionState?: SessionState;
  failure?: SessionFailurePayload | null;
  /**
   * The session resource the status row reads (S3): durable turn start,
   * current tool, work signals (children), pending decisions. Absent for
   * surfaces without a session (read-only rows, stories): no status row.
   */
  statusSession?: (SessionThreadStatusSession & Pick<SessionPayload, "instance_id">) | null;
  /** The daemon answered the operator's turn stop with `nothing-in-flight` (US-009.EC-2). */
  stopCompletionNote?: boolean;
  stoppedTurnProfile?: string;
  liveDataEnabled?: boolean;
  /**
   * Renders the transcript with no way to act on it.
   *
   * The composer and the decision dock are omitted rather than disabled: this
   * mode exists for a session the operator is allowed to read but not to touch,
   * and a greyed-out send button still asserts that sending is this surface's
   * business. Nothing here is a permission check — the daemon owns that.
   */
  readOnly?: boolean;
  /** The right-edge message trail; an always-on agent's main omits it (#1303). */
  messageTrail?: boolean;
  /** The agent's open move request, docked after the decision asks (`session-machine-handoff` S6). */
  moveDock?: ReactNode;
  /** Opens sessions from the transcript (subagent drill-in, Open parent); host-owned. */
  subagentNavigation?: SubagentNavigation | null;
  /** The parent of a delegated subagent session, for the "Subagent of" divider (S4). */
  subagentOrigin?: SubagentOriginContextValue | null;
  /** The sent first message, until the transcript holds a message of the operator (side chats). */
  undeliveredMessage?: ReactNode;
  /** The window drawer that shows agent messages beside the conversation; null renders cards. */
  agentMessages?: SessionWindowDrawerStore | null;
  /** Custom empty-state renderer for zero-message sessions (used by always-on main sessions). */
  renderEmptyState?: (actions: { prefillPrompt: (text: string) => void }) => ReactNode;
}

function WindowSessionAgentMessagesProvider({
  drawer,
  readOnly,
  children,
}: {
  drawer: SessionWindowDrawerStore;
  readOnly: boolean;
  children: ReactNode;
}) {
  const index = useAgentMessageIndex();
  return (
    <AgentMessagesDrawerContext value={readOnly ? null : drawer}>
      <AgentMessageIndexContext value={readOnly ? null : index}>
        {children}
      </AgentMessageIndexContext>
    </AgentMessagesDrawerContext>
  );
}

/**
 * Each `SessionThread` owns its own agent-message drawer context: nested transcripts and side
 * chats pass nothing (`null`) so they reset both contexts and always render cards. Window threads
 * keep `WindowSessionAgentMessagesProvider` mounted across `readOnly` changes so disabling marks
 * never remounts the transcript subtree.
 */
function SessionAgentMessagesProvider({
  drawer,
  readOnly,
  children,
}: {
  drawer: SessionWindowDrawerStore | null;
  readOnly: boolean;
  children: ReactNode;
}) {
  if (drawer === null) {
    return (
      <AgentMessagesDrawerContext value={null}>
        <AgentMessageIndexContext value={null}>{children}</AgentMessageIndexContext>
      </AgentMessagesDrawerContext>
    );
  }
  return (
    <WindowSessionAgentMessagesProvider drawer={drawer} readOnly={readOnly}>
      {children}
    </WindowSessionAgentMessagesProvider>
  );
}

function inactivePlaceholder(
  sessionState: SessionState | undefined,
  startupFailed: boolean,
  locale: Locale
): string | undefined {
  if (sessionState === "starting") return m.web_chat_session_is_starting({}, { locale });
  if (startupFailed) return m.web_chat_session_failed_to_start({}, { locale });
  return undefined;
}

function resolveActiveTurnId(
  liveDataEnabled: boolean,
  sessionState: SessionState | undefined,
  statusSession: SessionThreadProps["statusSession"]
): string | undefined {
  if (!liveDataEnabled || sessionState === "stopped") return undefined;
  return statusSession?.activity?.turn_id ?? undefined;
}

function SessionThreadDecisionSlot({
  workspaceId,
  sessionId,
  liveDataEnabled,
  moveDock,
}: {
  workspaceId?: string;
  sessionId: string;
  liveDataEnabled: boolean;
  moveDock?: ReactNode;
}) {
  if (!workspaceId) return moveDock ?? null;
  return (
    <>
      <SessionDecisionDock
        enabled={liveDataEnabled}
        sessionId={sessionId}
        workspaceId={workspaceId}
      />
      {moveDock}
    </>
  );
}

/**
 * The session surface composition root: pinned goal zone above the transcript
 * scroller, the viewport itself, and the composer zone (goal-command notice,
 * decision dock, and composer with the quote chip in its stack) below it.
 */
export function SessionThread({
  sessionId,
  agentName,
  workspaceId,
  canPrompt,
  onCancelPrompt,
  onQueuePrompt,
  onSteerPrompt,
  isBusyInputPending = false,
  isSessionRunning = false,
  stopPhase = "idle",
  allowBusyInput = true,
  busyInputDefaultMode,
  queuedPrompts = EMPTY_QUEUED_PROMPTS,
  onRemoveQueuedPrompt,
  onReplaceQueuedPrompt,
  onSteerQueuedPrompt,
  onClearQueue,
  queueCap,
  unconfirmedSends,
  onRetryUnconfirmedSend,
  onDiscardUnconfirmedSend,
  contentInset = SESSION_THREAD_CONTENT_INSET_DEFAULT,
  acpSessionId,
  sessionState,
  failure,
  statusSession = null,
  stopCompletionNote = false,
  stoppedTurnProfile,
  liveDataEnabled = true,
  runtimeControl,
  environmentControl,
  contextControl,
  mcpControl,
  subagentControl,
  monitorControl,
  processControl,
  commandCatalog,
  commandCatalogStatus,
  onCommandCatalogOpen,
  onCommandAction,
  submitInterceptor,
  promptImageCapability = "unknown",
  promptEmbeddedContextCapability = "unknown",
  readOnly = false,
  messageTrail = true,
  moveDock,
  subagentNavigation = null,
  subagentOrigin = null,
  undeliveredMessage,
  agentMessages = null,
  renderEmptyState,
  autoFocus = false,
}: SessionThreadProps) {
  const locale = useLocale();

  const thread = useSessionThreadState({
    acpSessionId,
    canPrompt,
    isSessionRunning,
    onCancelPrompt,
    readOnly,
    sessionFailure: failure,
    sessionId,
    sessionState,
  });
  const messageEdit = useSessionMessageEdit(thread.composer);
  const { browserScope, withAnnotations } = useSessionBrowserComposer(sessionId, workspaceId);
  // One scroll owner for the viewport and the rows that change height (ADR-007).
  const scrollStore = useStore(threadScrollLogic);
  // Steering an already-streaming turn snaps the viewport to the end instead
  // of animating (US-024.EC-3); a steer on an idle turn anchors like a send.
  const handleSteerPrompt: SessionBusyInputHandler | undefined = onSteerPrompt
    ? draft => {
        scrollStore.trigger.steerRequested({ streaming: thread.runtimeRunning });
        return onSteerPrompt(draft);
      }
    : undefined;
  // A pending question blocks the turn: a steer or queue send answers it instead (#1821).
  const clarificationAnswer = useClarificationComposerAnswer({
    allowBusyInput,
    enabled: liveDataEnabled,
    readOnly,
    sessionId,
    stopPhase,
    workspaceId,
  });
  const activeTurnId = resolveActiveTurnId(liveDataEnabled, sessionState, statusSession);
  const emptyState = renderEmptyState
    ? renderEmptyState({ prefillPrompt: thread.composer.replaceComposer })
    : undefined;
  const credentialDock = (
    <SessionCredentialDock
      canAnswer={!readOnly}
      enabled={liveDataEnabled}
      key={sessionId}
      sessionId={sessionId}
      workspaceId={workspaceId ?? ""}
    />
  );
  const content = (
    <ThreadPrimitive.Root
      className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
      data-thread-root=""
    >
      <ThreadScrollStoreContext.Provider value={scrollStore}>
        <SessionTurnOutcomesProvider activeTurnId={activeTurnId} running={thread.runtimeRunning}>
          <SteerProvenanceProvider>
            <SessionAgentMessagesProvider drawer={agentMessages} readOnly={readOnly}>
              <SessionThreadReadOnlyProvider readOnly={readOnly}>
                <SessionThreadLiveDataProvider liveDataEnabled={liveDataEnabled}>
                  <SessionMessageEditContext value={readOnly ? null : messageEdit}>
                    {workspaceId && sessionState !== "starting" ? (
                      <ThreadContentRail inset={contentInset}>
                        <SessionGoalHeaderContainer
                          enabled={liveDataEnabled}
                          onPrefillComposer={readOnly ? undefined : thread.composer.prefillComposer}
                          sessionId={sessionId}
                          workspaceId={workspaceId}
                          sessionState={sessionState}
                          stopping={stopPhase === "stopping"}
                          readOnly={readOnly}
                          alwaysOn={!readOnly && Boolean(statusSession?.instance_id)}
                        />
                      </ThreadContentRail>
                    ) : null}
                    <ThreadViewport
                      agentName={agentName}
                      sessionId={sessionId}
                      isSessionRunning={thread.runtimeRunning}
                      contentInset={contentInset}
                      sessionState={sessionState}
                      failure={failure}
                      startupFailed={thread.startupFailed}
                      messageTrail={messageTrail}
                      emptyState={emptyState}
                      undeliveredMessage={undeliveredMessage}
                    />
                    <ThreadContentRail
                      inset={contentInset}
                      className="flex flex-col gap-transcript-inline-gap"
                    >
                      <SessionGoalCommandFeedback
                        sessionId={sessionId}
                        workspaceId={workspaceId ?? ""}
                      />
                      {/* End-of-transcript truth about the live view (S4): a stated history reset, or a dead stream with Try again. */}
                      <SessionTransportHistoryResetNotice />
                      <LoadedTransportFailureNotice />
                      {workspaceId ? (
                        <RelayedWaitingMarker sessionId={sessionId} workspaceId={workspaceId} />
                      ) : null}
                      <SessionThreadStatusRow
                        session={statusSession}
                        stopCompletionNote={stopCompletionNote}
                        stopping={stopPhase === "stopping" || sessionState === "stopping"}
                        running={thread.runtimeRunning}
                        liveDataEnabled={liveDataEnabled}
                        reducedMotion={thread.reducedMotion}
                      />
                    </ThreadContentRail>
                    {readOnly ? (
                      <ThreadContentRail inset={contentInset}>{credentialDock}</ThreadContentRail>
                    ) : (
                      <SessionComposer
                        sessionId={sessionId}
                        quoteSlot={
                          <>
                            <SessionTerminalQuoteSlot sessionId={sessionId} />
                            {workspaceId && (
                              <SessionBrowserAnnotationRail
                                sessionId={sessionId}
                                scope={browserScope}
                              />
                            )}
                          </>
                        }
                        composerState={thread.renderedComposer}
                        contentInset={contentInset}
                        decisionDock={
                          <SessionThreadDecisionSlot
                            liveDataEnabled={liveDataEnabled}
                            moveDock={moveDock}
                            sessionId={sessionId}
                            workspaceId={workspaceId}
                          />
                        }
                        editorBanner={
                          <>
                            {credentialDock}
                            <SessionSubagentBanner
                              parentTurnRunning={thread.runtimeRunning}
                              stoppedTurnProfile={stoppedTurnProfile}
                            />
                          </>
                        }
                        canPrompt={thread.lifecycleCanPrompt}
                        onCancelPrompt={thread.handleCancelPrompt}
                        onQueuePrompt={clarificationAnswer.answering(
                          withAnnotations(onQueuePrompt)
                        )}
                        onSteerPrompt={clarificationAnswer.answering(
                          withAnnotations(handleSteerPrompt)
                        )}
                        placeholder={clarificationAnswer.placeholder}
                        isBusyInputPending={isBusyInputPending}
                        isSessionRunning={thread.runtimeRunning}
                        stopPhase={stopPhase}
                        allowBusyInput={allowBusyInput}
                        busyInputDefaultMode={busyInputDefaultMode}
                        queuedPrompts={queuedPrompts}
                        onRemoveQueuedPrompt={onRemoveQueuedPrompt}
                        onReplaceQueuedPrompt={onReplaceQueuedPrompt}
                        onSteerQueuedPrompt={onSteerQueuedPrompt}
                        onClearQueue={onClearQueue}
                        queueCap={queueCap}
                        unconfirmedSends={unconfirmedSends}
                        onRetryUnconfirmedSend={onRetryUnconfirmedSend}
                        onDiscardUnconfirmedSend={onDiscardUnconfirmedSend}
                        inactivePlaceholder={inactivePlaceholder(
                          sessionState,
                          thread.startupFailed,
                          locale
                        )}
                        runtimeControl={runtimeControl}
                        environmentControl={environmentControl}
                        contextControl={contextControl}
                        mcpControl={mcpControl}
                        subagentControl={subagentControl}
                        monitorControl={monitorControl}
                        processControl={processControl}
                        commandCatalog={commandCatalog}
                        commandCatalogStatus={commandCatalogStatus}
                        onCommandCatalogOpen={onCommandCatalogOpen}
                        onCommandAction={onCommandAction}
                        submitInterceptor={submitInterceptor}
                        autoFocus={autoFocus}
                        promptImageCapability={promptImageCapability}
                        promptEmbeddedContextCapability={promptEmbeddedContextCapability}
                      />
                    )}
                    <SessionComposerSync
                      sessionId={sessionId}
                      composer={thread.composer}
                      canPrompt={thread.lifecycleCanPrompt}
                      onEmptied={messageEdit.composerEmptied}
                    />
                  </SessionMessageEditContext>
                </SessionThreadLiveDataProvider>
              </SessionThreadReadOnlyProvider>
            </SessionAgentMessagesProvider>
          </SteerProvenanceProvider>
        </SessionTurnOutcomesProvider>
      </ThreadScrollStoreContext.Provider>
    </ThreadPrimitive.Root>
  );
  // One roster subscription for the transcript, the composer banner and the status line.
  return (
    <SubagentNavigationContext value={subagentNavigation}>
      <SubagentOriginContext value={subagentOrigin}>
        <SessionSubagentsProvider workspaceId={workspaceId ?? ""} sessionId={sessionId}>
          <SessionThreadDropPane
            canPrompt={thread.lifecycleCanPrompt}
            edit={messageEdit}
            readOnly={readOnly}
            sessionId={sessionId}
          >
            {content}
          </SessionThreadDropPane>
        </SessionSubagentsProvider>
      </SubagentOriginContext>
    </SubagentNavigationContext>
  );
}
