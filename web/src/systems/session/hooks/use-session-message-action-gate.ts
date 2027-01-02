import { isOperatorPrompt } from "@compozy/client-core/transcript";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAuiState } from "@assistant-ui/react";
import { useIsMutating } from "@tanstack/react-query";

import { sessionKeys } from "../lib/query-keys";
import type { SessionRuntimeRenderContextValue } from "../lib/session-runtime-render-context-value";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

interface CurrentMessageState {
  id?: string;
  role?: string;
  metadata?: unknown;
}

function deriveMessageActionGate({
  context,
  currentMessage,
  isThreadRunning,
  rewindsPending,
}: {
  context: SessionRuntimeRenderContextValue | null;
  currentMessage: CurrentMessageState;
  isThreadRunning: boolean;
  rewindsPending: number;
}) {
  const messageId = typeof currentMessage.id === "string" ? currentMessage.id : "";
  const durable =
    context !== null &&
    currentMessage.role === "user" &&
    isOperatorPrompt(currentMessage.metadata) &&
    messageId.length > 0 &&
    context.durableMessageIds.has(messageId);
  const hasOpenDecision = context?.hasOpenDecision ?? false;
  const hasPendingInputs =
    context?.hasPendingInputs ??
    (context?.hasOpenDecision === undefined ? (context?.rewindBlocked ?? true) : false);
  const busyForEdit =
    isThreadRunning ||
    context?.sessionRunning === true ||
    rewindsPending > 0 ||
    hasOpenDecision ||
    hasPendingInputs ||
    (context?.rewindBlocked ?? false);
  const busyForRewind = rewindsPending > 0 || hasPendingInputs;

  return {
    context,
    messageId,
    durable,
    busy: busyForEdit,
    busyForEdit,
    busyForRewind,
    hasOpenDecision,
    hasPendingInputs,
  };
}

/**
 * Shared gates for message-level user actions ("Fork from here", "Edit message",
 * and "Rewind to here"):
 * - `durable`: a user message held by the daemon-owned transcript (never optimistic).
 * - `busy` / `busyForEdit`: blocked whenever a turn runs, an open decision waits,
 *   queued inputs exist, or a rewind mutation is in flight.
 * - `busyForRewind`: blocked only while queued inputs exist or a rewind is in flight;
 *   an active turn or cancelable open approval/clarification keeps "Rewind to here"
 *   enabled so the operator can confirm **Stop and rewind** (`_uiux.md` S1).
 */
export function useSessionMessageActionGate() {
  const computerId = useCurrentComputerId();
  const context = useSessionRuntimeRenderContext();
  const currentMessage = useAuiState(state => state.message as CurrentMessageState);
  const isThreadRunning = useAuiState(state => state.thread.isRunning);
  const workspaceId = context?.workspaceId ?? "";
  const rewindsPending = useIsMutating({
    mutationKey: sessionKeys.forComputer(computerId).rewindConversation(workspaceId),
  });
  return deriveMessageActionGate({ context, currentMessage, isThreadRunning, rewindsPending });
}
