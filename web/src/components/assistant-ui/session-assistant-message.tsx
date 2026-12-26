import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { MessagePrimitive, useAuiState } from "@assistant-ui/react";
import { AlertCircle } from "@compozy/ui/icons";
import { use } from "react";

import { cn } from "@/lib/utils";
import { Marker } from "@compozy/ui";
import { GOAL_FAILURE_MARKER } from "@/systems/session/lib/session-goal-chat-transport";
import { SessionSentReplies } from "@/systems/session/components/session-messages/session-sent-replies";
import { SessionSpeechSourceContext } from "@/systems/session/lib/session-speech-context";
import { assistantMessageHasContent } from "@/systems/session/lib/session-thinking-state";
import {
  SessionActiveTurnContext,
  SessionThreadRunningContext,
} from "@/systems/session/lib/session-turn-outcomes-context-value";
import { useAssistantMessagePlacement } from "./hooks/use-assistant-message-placement";
import { MessageActions } from "./message-actions";
import { formatMessageError, providerDiagnosticOwnsError } from "./session-thread-error";
import { SessionThreadErrorBoundary } from "./session-thread-error-boundary";
import { AssistantMessageTimeline } from "./session-timeline-render";

// Message-level failure as a one-line danger marker. Goal-command failures are
// owned by SessionGoalCommandErrorNotice in the composer zone, and a provider
// diagnostic already rendered by the timeline owns its own failure, never here.
function SessionMessageErrorNotice() {
  const error = useAuiState(state => {
    const status = state.message.status;
    if (status?.type !== "incomplete" || status.reason !== "error") {
      return null;
    }
    const message = formatMessageError(status.error);
    if (message !== null && providerDiagnosticOwnsError(state.message.content, message)) {
      return null;
    }
    return message;
  });

  if (error === null || error === GOAL_FAILURE_MARKER) {
    return null;
  }

  return (
    <Marker
      role="alert"
      data-testid="session-message-error"
      tone="destructive"
      icon={<AlertCircle />}
    >
      {error}
    </Marker>
  );
}

function useAssistantMessageTail(isTail: boolean, isSteerReceiptOnly: boolean) {
  const activeTurnId = use(SessionActiveTurnContext);
  const threadRunning = use(SessionThreadRunningContext);
  const inheritedSource = use(SessionSpeechSourceContext);
  const isRunning = useAuiState(state => {
    const status = state.message.status;
    return status?.type === "running" || status?.type === "incomplete";
  });
  // Read-only transcript projections omit `status.type = "running"`, so detect
  // an active tail directly above the live status row via thread/turn state too.
  // Completed steer-receipt-only messages keep turn-level separation even when
  // they are the visible tail of a running thread.
  const isActiveTail =
    isRunning || (isTail && !isSteerReceiptOnly && (threadRunning || activeTurnId !== undefined));

  return {
    isActiveTail,
    speechEligible:
      !isRunning && !isSteerReceiptOnly && (inheritedSource !== null || !isActiveTail),
  };
}

/**
 * One assistant turn: the derived timeline, its error marker, and hover meta.
 * No shell exists before content (ADR-006 rule 3): while the turn is only
 * running, the status row under the scroller reads "Thinking…" and this
 * message renders nothing — no bubble, no floating copy action. The turn
 * mounts with its first token, tool, or rich event; a failure before any
 * content mounts the error marker alone.
 */
export function AssistantMessage() {
  const locale = useLocale();

  const {
    traceCount,
    renders,
    hasRenderableContent,
    isSteerReceiptOnly,
    joinsPrevious,
    joinsNext,
    isTail,
  } = useAssistantMessagePlacement();
  const { isActiveTail, speechEligible } = useAssistantMessageTail(isTail, isSteerReceiptOnly);
  const hasContent = useAuiState(state => assistantMessageHasContent(state.message.content));

  if (!renders) {
    return null;
  }

  // Consecutive assistant messages keep the inline rhythm; only a turn boundary
  // opens the turn gap, and an active tail keeps inline spacing above the live
  // status row.
  return (
    <MessagePrimitive.Root
      data-testid="assistant-message"
      className={cn(
        "group/message flex w-full min-w-0",
        joinsPrevious ? null : "pt-1",
        joinsNext
          ? "pb-transcript-inline-gap"
          : isActiveTail
            ? "pb-transcript-message-y"
            : "pb-transcript-turn-gap"
      )}
    >
      <div className="flex min-w-0 flex-1 flex-col gap-transcript-inline-gap">
        {hasRenderableContent ? (
          <SessionThreadErrorBoundary>
            <AssistantMessageTimeline queueTraceCount={traceCount} />
          </SessionThreadErrorBoundary>
        ) : null}
        <SessionSentReplies />
        <SessionMessageErrorNotice />
        {hasContent ? (
          <MessageActions
            align="start"
            copyLabel={m.web_chat_copy_message({}, { locale })}
            testId="assistant-message-actions"
            speechEligible={speechEligible}
          />
        ) : null}
      </div>
    </MessagePrimitive.Root>
  );
}
