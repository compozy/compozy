import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { type ThreadMessage, useAuiState } from "@assistant-ui/react";
import { useIsMutating } from "@tanstack/react-query";

import {
  hasUnreconciledRuntimeMessages,
  mergeSessionThreadReadModel,
  transcriptMessageIDs,
} from "../lib/session-thread-read-model";
import { sessionKeys } from "../lib/query-keys";
import type { SessionState } from "../types";
import { useSessionLiveTail, type SessionStreamEventSourceFactory } from "./use-session-live-tail";

interface UseMergedSessionRuntimeTranscriptOptions {
  sessionId: string;
  workspaceId: string;
  eventSourceFactory?: SessionStreamEventSourceFactory;
  hasLocalRuntimeTail: boolean;
  liveTailEnabled: boolean;
  resetGeneration?: number;
  sessionState?: SessionState;
  skipDetailQuery?: boolean;
}

export function useMergedSessionRuntimeTranscript({
  sessionId,
  workspaceId,
  eventSourceFactory,
  hasLocalRuntimeTail,
  liveTailEnabled,
  resetGeneration,
  sessionState,
  skipDetailQuery,
}: UseMergedSessionRuntimeTranscriptOptions) {
  const computerId = useCurrentComputerId();
  const runtimeMessages = useAuiState(state => state.thread.messages);
  const runtimeIsRunning = useAuiState(state => state.thread.isRunning);
  const transcript = useSessionLiveTail({
    enabled: liveTailEnabled,
    eventSourceFactory,
    resetGeneration,
    sessionId,
    sessionState,
    skipDetailQuery,
    workspaceId,
  });
  const clearConversationPending =
    useIsMutating({
      exact: true,
      mutationKey: sessionKeys.forComputer(computerId).clearConversation(workspaceId),
      predicate: mutation => mutation.state.variables === sessionId,
    }) > 0;
  const rewindConversationPending =
    useIsMutating({
      exact: true,
      mutationKey: sessionKeys.forComputer(computerId).rewindConversation(workspaceId),
      predicate: mutation => {
        const variables = mutation.state.variables;
        return (
          typeof variables === "object" &&
          variables !== null &&
          "sessionId" in variables &&
          variables.sessionId === sessionId
        );
      },
    }) > 0;
  const conversationResetPending = clearConversationPending || rewindConversationPending;
  const hasOptimisticRuntimeMessage = runtimeMessages.some(isOptimisticRuntimeMessage);
  const hasUnreconciledRuntimeTail = hasUnreconciledRuntimeMessages({
    transcriptMessages: transcript.messages,
    runtimeMessages,
  });

  const includeRuntimeTail =
    !conversationResetPending &&
    runtimeMessages.length > 0 &&
    hasUnreconciledRuntimeTail &&
    (runtimeIsRunning || hasLocalRuntimeTail || hasOptimisticRuntimeMessage);
  const messages = mergeSessionThreadReadModel({
    transcriptMessages: transcript.messages,
    runtimeMessages,
    includeRuntimeTail,
  });
  const durableMessageIds = transcriptMessageIDs(transcript.messages);

  return {
    ...transcript,
    durableMessageIds,
    liveMessages: runtimeMessages,
    messages,
  };
}

function isOptimisticRuntimeMessage(message: ThreadMessage): boolean {
  return message.metadata?.isOptimistic === true;
}
