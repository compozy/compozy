import { useAuiState } from "@assistant-ui/react";

import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { useSteerProvenance } from "@/systems/session/hooks/use-steer-provenance";

import {
  assistantMessagePlacement,
  type AssistantMessagePlacement,
} from "../session-assistant-message.logic";

/**
 * Whether the message draws, what it draws, and how it sits in the agent's run:
 * dock-only pending interactions and hidden steer markers mount no empty shell,
 * and consecutive drawn assistant messages join into one inline rhythm.
 */
export function useAssistantMessagePlacement(): AssistantMessagePlacement {
  const provenance = useSteerProvenance();
  const expiredInteractions = useSessionRuntimeRenderContext()?.expiredInteractions;
  return useAuiState(state =>
    assistantMessagePlacement(
      state.thread.messages,
      state.message.id,
      provenance,
      expiredInteractions
    )
  );
}
