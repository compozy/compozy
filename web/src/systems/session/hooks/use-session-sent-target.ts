import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAgentInstances } from "@/systems/agent";

import { useSessionLabel } from "../components/session-messages/use-session-label";

/**
 * The session a "Sent to" card names, and whether it is an always-on agent that is paused right now
 * (S12): a `delivery: held` send stays held only while that is true.
 */
export function useSessionSentTarget({
  sessionId,
  workspaceId,
  currentWorkspaceId,
}: {
  sessionId: string;
  workspaceId: string;
  currentWorkspaceId: string;
}) {
  const target = useSessionLabel({ sessionId, workspaceId, currentWorkspaceId, agentName: null });
  const computerId = useCurrentComputerId();
  const paused = useAgentInstances(computerId).some(
    instance =>
      sessionId !== "" && instance.main_session_id === sessionId && instance.state === "paused"
  );
  return { target, paused };
}
