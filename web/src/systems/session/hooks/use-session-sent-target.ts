import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useComputers } from "@/systems/computers";
import { useAgentInstances } from "@/systems/agent";

import type { SessionReplyMeta } from "../lib/session-message-payload";
import { useSessionLabel } from "../components/session-messages/use-session-label";

/**
 * The session a "Sent to" card names, and whether it is an always-on agent that is paused right now
 * (S12): a `delivery: held` send stays held only while that is true.
 */
export function useSessionSentTarget({
  sessionId,
  targetComputer,
  peer,
  workspaceId,
  currentWorkspaceId,
}: {
  sessionId: string;
  targetComputer?: string;
  peer?: SessionReplyMeta;
  workspaceId: string;
  currentWorkspaceId: string;
}) {
  const { computers } = useComputers({ enabled: Boolean(targetComputer) });
  const known = targetComputer
    ? (computers.find(item => item.id === targetComputer) ??
      computers.find(item => item.name === targetComputer))
    : undefined;
  const address =
    peer ??
    (targetComputer
      ? { computerId: known?.id ?? targetComputer, computerName: known?.name ?? targetComputer }
      : null);
  const target = useSessionLabel({
    sessionId,
    workspaceId,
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
