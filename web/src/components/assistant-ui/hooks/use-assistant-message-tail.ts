import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { SessionSpeechSourceContext } from "@/systems/session/lib/session-speech-context";
import { speechMessageHasFailedTurn } from "@/systems/session/lib/session-speech-failure";
import { isRecord, partTurnId } from "@/systems/session/lib/timeline-message-parts";
import {
  SessionActiveTurnContext,
  SessionThreadRunningContext,
} from "@/systems/session/lib/session-turn-outcomes-context-value";

export function useAssistantMessageTail(isTail: boolean, isSteerReceiptOnly: boolean) {
  const activeTurnId = use(SessionActiveTurnContext);
  const threadRunning = use(SessionThreadRunningContext);
  const inheritedSource = use(SessionSpeechSourceContext);
  const isRunning = useAuiState(state => {
    const status = state.message.status;
    return status?.type === "running" || status?.type === "incomplete";
  });
  const failedTurn = useAuiState(state => speechMessageHasFailedTurn(state.message));
  const belongsToActiveTurn = useAuiState(state => {
    if (!activeTurnId || inheritedSource !== null) return false;
    const message = state.message;
    if (message.id === activeTurnId) return true;
    const metadata = message.metadata?.custom;
    if (metadata?.turn_id === activeTurnId || metadata?.turnId === activeTurnId) return true;
    return message.content.some(
      part => isRecord(part) && partTurnId(part, undefined) === activeTurnId
    );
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
      !isRunning &&
      !failedTurn &&
      !belongsToActiveTurn &&
      !isSteerReceiptOnly &&
      (inheritedSource !== null || !isActiveTail),
  };
}
