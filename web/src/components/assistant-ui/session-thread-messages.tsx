import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { ReadonlyThreadProvider, ThreadPrimitive, useAuiState } from "@assistant-ui/react";
import type { VirtualItem } from "@tanstack/react-virtual";
import { type ComponentProps, type ContextType, type ReactNode, use, useEffect } from "react";

import {
  SessionContinueDivider,
  SessionContinueEmptyChild,
  SessionLoadOlderButton,
  SessionOriginContext,
} from "@/systems/session";

import {
  recordSessionDebugEvent,
  SESSION_DEBUG_EVENTS,
} from "@/systems/session/lib/session-observability";
import { toTimelineParts } from "@/systems/session/lib/timeline-message-parts";
import {
  extensionMessageSource,
  isOperatorPrompt,
  sessionMessageOrigin,
} from "@/systems/session/lib/session-message-payload";
import { sessionMessageWake } from "@/systems/session/lib/session-message-wakes";
import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import {
  AgentMessageMark,
  WithoutAgentMessages,
} from "@/systems/session/components/agent-messages/agent-message-mark";
import { resolveAgentMessageRow } from "./session-agent-message-parts";
import { SubagentOriginContext } from "@/systems/session/contexts/session-subagents-context-value";
import { DisclosureOwner } from "@/systems/session/contexts/disclosure-owner";
import { useDisclosureChoice } from "@/systems/session/hooks/use-disclosure-choice";
import { SubagentOriginDivider } from "@/systems/session/components/subagents/subagent-origin-divider";
import { HeldActionTurnReceipt } from "@/systems/session/components/session-held-actions";
import { AssistantMessage } from "./session-assistant-message";
import { deriveSessionRows } from "./session-timeline.logic";
import { ThreadStatePane } from "./session-thread-states";
import { UserMessage } from "./session-user-message";
import { SessionInheritedConversation } from "./session-inherited-conversation";
import {
  SessionAgentMessage,
  SessionAutomatedMessage,
  SessionChildWakeMessage,
  SessionChildrenWakeMessage,
  SessionSubagentWakeMessage,
  SessionMonitorWakeMessage,
  SessionReplyMessage,
} from "./session-agent-message";
import { SessionInboundGroupSlot, SessionInboundGroupsProvider } from "./session-inbound-group";
import { SessionHiddenReportsProvider } from "@/systems/session/lib/session-hidden-reports-context";
import {
  type SessionFailurePayload,
  type SessionState,
  useSessionTranscriptThreadState,
  useSessionTransportState,
} from "@/systems/session";

function SessionThreadMessageContent() {
  const locale = useLocale();

  const role = useAuiState(state => state.message.role);
  const metadata = useAuiState(state => state.message.metadata);

  const wake = sessionMessageWake(metadata, locale);
  switch (wake?.kind) {
    case "approval":
      return <HeldActionTurnReceipt approvalId={wake.approvalId} />;
    case "reply":
      return <SessionReplyMessage reply={wake.reply} />;
    case "monitor":
      return <SessionMonitorWakeMessage wake={wake.monitor} />;
    case "child":
      return <SessionChildWakeMessage child={wake.child} />;
    case "children":
      return <SessionChildrenWakeMessage />;
    case "subagent":
      return <SessionSubagentWakeMessage />;
  }
  if (role === "user") {
    if (isOperatorPrompt(metadata)) return <UserMessage />;
    const origin = sessionMessageOrigin(metadata);
    return origin ? (
      <SessionAgentMessage origin={origin} />
    ) : (
      <SessionAutomatedMessage source={extensionMessageSource(metadata, locale)} />
    );
  }
  if (role === "assistant") {
    return <AssistantMessage />;
  }
  return null;
}

function SessionThreadMessage() {
  const messageId = useAuiState(state => state.message.id);
  const drawer = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);
  const rowMark = resolveAgentMessageRow(drawer, agentMessages, messageId, null);
  if (rowMark?.kind === "mark") {
    return <AgentMessageMark className="pt-1 pb-transcript-turn-gap" mark={rowMark.mark} />;
  }
  if (rowMark?.kind === "hidden") return null;
  return (
    <DisclosureOwner id={messageId}>
      <SessionThreadMessageContent />
    </DisclosureOwner>
  );
}

type MessageComponents = ComponentProps<typeof ThreadPrimitive.Unstable_MessageById>["components"];

const MESSAGE_COMPONENTS: MessageComponents = { Message: SessionThreadMessage };

interface InheritedDisclosure {
  expanded: boolean;
  toggle: () => void;
}

/** The collapsed inherited conversation, when the derive carried something. */
function InheritedBlock({
  origin,
  inherited,
}: {
  origin: NonNullable<ContextType<typeof SessionOriginContext>>;
  inherited: InheritedDisclosure;
}) {
  if (!origin.inherited) return null;
  return (
    <WithoutAgentMessages>
      <SessionInheritedConversation
        expanded={inherited.expanded}
        inherited={origin.inherited}
        messageComponents={MESSAGE_COMPONENTS}
        onToggle={inherited.toggle}
        // A moved copy reads its earlier conversation from itself.
        sourceSessionId={origin.origin?.parentSessionId ?? origin.inherited.sessionId}
      />
    </WithoutAgentMessages>
  );
}

/** Where a derived child came from: what it inherited, then the divider opening its own turns. */
function DerivedChildOrigin({
  origin,
  inherited,
}: {
  origin: NonNullable<ContextType<typeof SessionOriginContext>>;
  inherited: InheritedDisclosure;
}) {
  return (
    <>
      <InheritedBlock inherited={inherited} origin={origin} />
      {origin.origin ? (
        <SessionContinueDivider onOpenSource={origin.onOpenSource} origin={origin.origin} />
      ) : null}
    </>
  );
}

function ThreadMessageRows({
  messageIds,
  measureVirtualElement,
  virtualItems,
  virtualTotalSize,
  leadingItemCount,
  isFetchingOlder,
  loadOlder,
  inherited,
  leadingMessage,
}: {
  messageIds: readonly string[];
  measureVirtualElement: (element: HTMLDivElement | null) => void;
  virtualItems: VirtualItem[];
  virtualTotalSize: number;
  leadingItemCount: number;
  isFetchingOlder: boolean;
  loadOlder: () => void;
  inherited: InheritedDisclosure;
  /** Opens the transcript, above its first row. */
  leadingMessage: ReactNode;
}) {
  const origin = use(SessionOriginContext);
  const subagentOrigin = use(SubagentOriginContext);
  const paddingTop = virtualItems[0]?.start ?? 0;
  const paddingBottom = Math.max(0, virtualTotalSize - (virtualItems.at(-1)?.end ?? 0));

  return (
    <div className="w-full" style={{ paddingTop, paddingBottom }} data-testid="thread-messages">
      {virtualItems.map(virtualItem => {
        if (leadingItemCount > 0 && virtualItem.index === 0) {
          return (
            <div
              key={virtualItem.key}
              ref={measureVirtualElement}
              data-index={virtualItem.index}
              className="w-full"
            >
              <SessionLoadOlderButton isLoading={isFetchingOlder} onClick={loadOlder} />
            </div>
          );
        }

        const messageIndex = virtualItem.index - leadingItemCount;
        if (messageIndex < 0 || messageIndex >= messageIds.length) {
          return null;
        }
        const messageId = messageIds[messageIndex];
        if (!messageId) return null;

        return (
          <div
            key={virtualItem.key}
            ref={measureVirtualElement}
            data-index={virtualItem.index}
            data-message-id={messageId}
            data-message-index={messageIndex}
            data-testid="thread-message-row"
            className="w-full"
          >
            {/* The derived child's own transcript starts here; what it inherited sits above. */}
            {origin && messageIndex === 0 && leadingItemCount === 0 ? (
              <DerivedChildOrigin inherited={inherited} origin={origin} />
            ) : null}
            {/* A delegated subagent's transcript opens with its parent (S4). */}
            {subagentOrigin && messageIndex === 0 && leadingItemCount === 0 ? (
              <SubagentOriginDivider
                parent={subagentOrigin.parent}
                onOpenParent={subagentOrigin.onOpenParent}
              />
            ) : null}
            {messageIndex === 0 ? leadingMessage : null}
            <SessionInboundGroupSlot messageId={messageId}>
              <ThreadPrimitive.Unstable_MessageById
                messageId={messageId}
                components={MESSAGE_COMPONENTS}
              />
            </SessionInboundGroupSlot>
          </div>
        );
      })}
    </div>
  );
}

// Status events (hook dispatches, usage, progress ticks) are transcript messages that
// render nothing, so a transcript holding only those has said nothing yet.
function hasNarrativeMessage(
  messages: ReturnType<typeof useSessionTranscriptThreadState>["messages"],
  locale: Locale
): boolean {
  return messages.some(
    message =>
      message.role === "user" ||
      sessionMessageWake(message.metadata, locale) !== null ||
      deriveSessionRows(toTimelineParts(message), undefined, locale).length > 0
  );
}

// A derived child's placeholder shows only once the transcript settled with no
// sync, startup, or failure state that the status pane must explain instead.
function isDerivedChildReady({
  transcriptStatus,
  syncFailure,
  sessionState,
  startupFailed,
  failure,
}: {
  transcriptStatus: ReturnType<typeof useSessionTranscriptThreadState>["status"];
  syncFailure: unknown;
  sessionState?: SessionState;
  startupFailed: boolean;
  failure?: SessionFailurePayload | null;
}): boolean {
  return (
    transcriptStatus === "success" &&
    syncFailure === null &&
    sessionState !== "starting" &&
    !(startupFailed && failure)
  );
}

// Before its first message a derived child shows only where it came from;
// while that first prompt runs, the divider stands alone above the status row.
function DerivedChildPlaceholder({
  origin,
  isSessionRunning,
  inherited,
}: {
  origin: NonNullable<ContextType<typeof SessionOriginContext>>;
  isSessionRunning: boolean;
  inherited: InheritedDisclosure;
}) {
  if (isSessionRunning || !origin.origin) {
    return <DerivedChildOrigin inherited={inherited} origin={origin} />;
  }
  return (
    <>
      <InheritedBlock inherited={inherited} origin={origin} />
      <SessionContinueEmptyChild
        nativeClone={origin.inherited?.nativeClone ?? false}
        onOpenSource={origin.onOpenSource}
        origin={origin.origin}
      />
    </>
  );
}

// Older history still unloaded can hold a message of the operator.
function mayHoldOperatorMessage(
  messages: ReturnType<typeof useSessionTranscriptThreadState>["messages"],
  showLoadOlder: boolean
): boolean {
  return showLoadOlder || messages.some(message => message.role === "user");
}

/**
 * A transcript that says nothing yet. The sent message tells more than a loading, starting or
 * empty pane, so it replaces them. A failure pane stays below it.
 */
function SilentThread({
  leadingMessage,
  pane,
  showLoadOlder,
  isFetchingOlder,
  loadOlder,
}: {
  leadingMessage: ReactNode;
  pane: ComponentProps<typeof ThreadStatePane>;
  showLoadOlder: boolean;
  isFetchingOlder: boolean;
  loadOlder: () => void;
}) {
  const failed =
    pane.status === "error" ||
    Boolean(pane.syncFailure) ||
    Boolean(pane.startupFailed && pane.failure);
  return (
    <>
      {showLoadOlder ? (
        <SessionLoadOlderButton isLoading={isFetchingOlder} onClick={loadOlder} />
      ) : null}
      {leadingMessage}
      {leadingMessage && !failed ? null : <ThreadStatePane {...pane} />}
    </>
  );
}

export function ThreadMessages({
  agentName,
  sessionId,
  isSessionRunning,
  messageCount,
  transcriptStatus,
  transcriptError,
  retryTranscript,
  transcriptMessages,
  measureVirtualElement,
  virtualItems,
  virtualTotalSize,
  leadingItemCount,
  showLoadOlder,
  isFetchingOlder,
  loadOlder,
  sessionState,
  failure,
  startupFailed,
  onJumpToMessage,
  emptyState,
  undeliveredMessage = null,
}: {
  agentName: string;
  sessionId: string;
  isSessionRunning: boolean;
  messageCount: number;
  transcriptStatus: ReturnType<typeof useSessionTranscriptThreadState>["status"];
  transcriptError: ReturnType<typeof useSessionTranscriptThreadState>["error"];
  retryTranscript: () => void;
  transcriptMessages: ReturnType<typeof useSessionTranscriptThreadState>["messages"];
  measureVirtualElement: (element: HTMLDivElement | null) => void;
  virtualItems: VirtualItem[];
  virtualTotalSize: number;
  leadingItemCount: number;
  showLoadOlder: boolean;
  isFetchingOlder: boolean;
  loadOlder: () => void;
  sessionState?: SessionState;
  failure?: SessionFailurePayload | null;
  startupFailed: boolean;
  /** Scrolls the transcript to one of its messages (an "In reply" jump). */
  onJumpToMessage?: (threadMessageId: string) => void;
  /** Optional custom empty state rendered when the session has zero narrative messages. */
  emptyState?: ReactNode;
  /** The sent first message, until the transcript holds a message of the operator. */
  undeliveredMessage?: ReactNode;
}) {
  const locale = useLocale();

  const transport = useSessionTransportState();
  const origin = use(SessionOriginContext);
  // Held here, not in the virtualized first row, so the block stays open while
  // that row scrolls out of the window and back.
  const [inheritedChoice, chooseInherited] = useDisclosureChoice("inherited");
  const inheritedExpanded = inheritedChoice === true;
  const inherited: InheritedDisclosure = {
    expanded: inheritedExpanded,
    toggle: () => chooseInherited(!inheritedExpanded),
  };
  const syncFailure =
    transport.phase === "failed" && transport.failure !== null
      ? { attempts: transport.failure.attempts, retry: transport.retry }
      : null;
  const emptyWhileActive = messageCount === 0 && transcriptStatus === "success" && isSessionRunning;
  useEffect(() => {
    if (!emptyWhileActive) {
      return;
    }
    recordSessionDebugEvent(SESSION_DEBUG_EVENTS.threadEmptyWhileActive, {
      agent_name: agentName,
      message_count: messageCount,
      session_id: sessionId,
      transcript_status: transcriptStatus,
    });
  }, [agentName, emptyWhileActive, messageCount, sessionId, transcriptStatus]);

  const leadingMessage = mayHoldOperatorMessage(transcriptMessages, showLoadOlder)
    ? null
    : undeliveredMessage;
  // Nothing said yet: no messages, or only status events that render no row. With
  // older history still unloaded the window cannot claim the session is empty.
  const saidNothing =
    messageCount === 0 || (!showLoadOlder && !hasNarrativeMessage(transcriptMessages, locale));
  if (
    origin !== null &&
    saidNothing &&
    isDerivedChildReady({ transcriptStatus, syncFailure, sessionState, startupFailed, failure })
  ) {
    return (
      <DerivedChildPlaceholder
        inherited={inherited}
        isSessionRunning={isSessionRunning}
        origin={origin}
      />
    );
  }

  if (saidNothing) {
    return (
      <SilentThread
        isFetchingOlder={isFetchingOlder}
        leadingMessage={leadingMessage}
        loadOlder={loadOlder}
        pane={{
          status: transcriptStatus,
          agentName,
          error: transcriptError,
          onRetry: retryTranscript,
          sessionState,
          failure,
          startupFailed,
          isSessionRunning,
          syncFailure,
          emptyState,
        }}
        showLoadOlder={showLoadOlder}
      />
    );
  }

  return (
    <ReadonlyThreadProvider messages={transcriptMessages}>
      <SessionHiddenReportsProvider>
        <SessionInboundGroupsProvider onJump={onJumpToMessage}>
          <ThreadMessageRows
            messageIds={transcriptMessages.map(message => message.id)}
            measureVirtualElement={measureVirtualElement}
            virtualItems={virtualItems}
            virtualTotalSize={virtualTotalSize}
            leadingItemCount={leadingItemCount}
            isFetchingOlder={isFetchingOlder}
            loadOlder={loadOlder}
            inherited={inherited}
            leadingMessage={leadingMessage}
          />
        </SessionInboundGroupsProvider>
      </SessionHiddenReportsProvider>
    </ReadonlyThreadProvider>
  );
}
