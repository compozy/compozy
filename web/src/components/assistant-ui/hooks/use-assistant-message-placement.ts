import { useAuiState } from "@assistant-ui/react";
import { use } from "react";

import { AgentMessageIndexContext } from "@/systems/session/contexts/agent-messages-context-value";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { useSteerProvenance } from "@/systems/session/hooks/use-steer-provenance";
import { SessionHiddenReportsContext } from "@/systems/session/lib/session-hidden-reports-context-value";

import {
  assistantMessagePlacement,
  type AssistantMessagePlacement,
} from "../session-assistant-message.logic";

/**
 * Whether the message draws, what it draws, and how it sits in the agent's run:
 * dock-only pending interactions, hidden steer markers, and folded away-digest
 * reports mount no empty shell, and consecutive drawn assistant messages join
 * into one inline rhythm.
 */
export function useAssistantMessagePlacement(): AssistantMessagePlacement {
  const provenance = useSteerProvenance();
  const expiredInteractions = useSessionRuntimeRenderContext()?.expiredInteractions;
  const hiddenReportIds = use(SessionHiddenReportsContext);
  const agentMessages = use(AgentMessageIndexContext);
  return useAuiState(state =>
    assistantMessagePlacement(
      state.thread.messages,
      state.message.id,
      provenance,
      expiredInteractions,
      hiddenReportIds,
      agentMessages
    )
  );
}
