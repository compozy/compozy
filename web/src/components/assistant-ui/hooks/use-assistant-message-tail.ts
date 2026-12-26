import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { SessionSpeechSourceContext } from "@/systems/session/lib/session-speech-context";
import { speechMessageHasFailedTurn } from "@/systems/session/lib/session-speech-failure";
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
      !isSteerReceiptOnly &&
      (inheritedSource !== null || !isActiveTail),
  };
}
