import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAgentIdentityView, useAgentInstances } from "@/systems/agent";
import {
  sessionPartyFace,
  type SessionMessageParty,
} from "@/systems/session/components/session-messages/session-message-party";
import { useSessionLabel } from "@/systems/session/components/session-messages/use-session-label";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import type { AgentMessagePeer } from "@/systems/session/lib/agent-message-types";

import { agentMessageWriterInk } from "../agent-message-ink";

export interface AgentMessagePeerView {
  party: SessionMessageParty;
  paused: boolean;
  writerInk: string;
}

/**
 * Resolves one peer of a drawer message: its live title and navigation party, whether it is an
 * always-on agent currently paused (for the "Held until it resumes" chip), and its writer ink.
 */
export function useAgentMessagePeer(
  peer: AgentMessagePeer,
  profileId?: string | null
): AgentMessagePeerView {
  const renderContext = useSessionRuntimeRenderContext();
  const currentWorkspaceId = renderContext?.workspaceId ?? "";
  const party = useSessionLabel({
    sessionId: peer.sessionId,
    workspaceId: peer.workspaceId,
    currentWorkspaceId,
    agentName: peer.agentName,
    titleAtSend: peer.titleAtSend,
    profileId: profileId ?? "",
    address: peer,
  });
  const currentComputerId = useCurrentComputerId();
  const computerId = party.computer?.id ?? currentComputerId;
  const paused = useAgentInstances(computerId).some(
    instance =>
      party.computer?.id !== null &&
      peer.sessionId !== "" &&
      instance.main_session_id === peer.sessionId &&
      instance.state === "paused"
  );
  const face = sessionPartyFace(party);
  const identity = useAgentIdentityView(face.agent ?? "", face.agentScope);
  const writerInk = party.alwaysOn
    ? agentMessageWriterInk(party.alwaysOn.appearance)
    : face.agent
      ? agentMessageWriterInk(identity.appearance)
      : agentMessageWriterInk(null);

  return { party, paused, writerInk };
}

/** Resolves this session's own agent identity and writer ink for outgoing bubbles and moments. */
export function useAgentMessageSelf(agentName: string) {
  const identity = useAgentIdentityView(agentName);
  const label = identity.label || agentName;
  const writerInk = agentMessageWriterInk(identity.appearance);
  return { identity, label, writerInk };
}
