import type { SessionReplyMeta, SessionSentMessagePart } from "@compozy/client-core/transcript";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAgentInstances } from "@/systems/agent";

import { useSessionLabel } from "../components/session-messages/use-session-label";

/**
 * The session a "Sent to" card names, and whether it is an always-on agent that is paused right now
 * (S12): a `delivery: held` send stays held only while that is true.
 */
export function useSessionSentTarget({
  part,
  peer,
  currentWorkspaceId,
}: {
  part: SessionSentMessagePart;
  peer?: SessionReplyMeta;
  currentWorkspaceId: string;
}) {
  const sessionId = part.targetSessionId;
  // Only an ID finds the computer. A name can belong to another computer now, so a record that has
  // only the name shows it without a link.
  const address = peer ?? {
    computerId: part.targetComputerId ?? part.targetComputer,
    computerName: part.targetComputerName ?? part.targetComputer,
  };
  const target = useSessionLabel({
    sessionId,
    workspaceId: part.targetWorkspaceId,
    currentWorkspaceId,
    agentName: peer?.targetAgentName ?? null,
    titleAtSend: peer?.targetTitle,
    address,
  });
  const current = useCurrentComputerId();
  const computerId = target.computer?.id ?? current;
  const paused = useAgentInstances(computerId).some(
    instance =>
      target.computer?.id !== null &&
      sessionId !== "" &&
      instance.main_session_id === sessionId &&
      instance.state === "paused"
  );
  return { target, paused };
}
