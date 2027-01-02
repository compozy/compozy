import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import type { SessionListTarget } from "@/systems/session";

import type {
  AgentPlaceActions,
  AgentPlaceHeld,
} from "../components/agent-profile/agent-place-card";
import { agentInstanceHeldWithoutMain } from "../lib/agent-instance";
import type { AgentTeamPlace } from "../lib/agent-team";
import { useAgentInstanceActions } from "./use-agent-instances";

/**
 * **Open** on a place of the agent: its main session, which starts when it is missing. A copy that
 * a move holds cannot start one, so it opens its move.
 */
export function useAgentPlaceOpen(
  places: readonly AgentTeamPlace[]
): Pick<AgentPlaceActions, "onOpen" | "held"> {
  const navigate = useNavigate();
  const { ensureMain } = useAgentInstanceActions();
  const [heldId, setHeldId] = useState<string | null>(null);
  const openSession = (session: Pick<SessionListTarget, "id" | "agent_name" | "computerId">) =>
    void navigate({
      to: "/agents/$name/sessions/$id",
      params: { name: session.agent_name, id: session.id },
      search: session.computerId ? { computer: session.computerId } : {},
    });
  const open = async ({ instance }: AgentTeamPlace) => {
    if (agentInstanceHeldWithoutMain(instance)) {
      setHeldId(instance.id);
      return;
    }
    const current = instance.main_session_id
      ? instance
      : await ensureMain(instance).catch(() => null);
    if (current?.main_session_id) {
      openSession({ id: current.main_session_id, agent_name: instance.agent_name });
    }
  };
  // The place leaves this state when its move ends, and its dialog closes with it.
  const place = places.find(
    ({ instance }) => instance.id === heldId && agentInstanceHeldWithoutMain(instance)
  );
  const held: AgentPlaceHeld | null = place
    ? { instance: place.instance, onClose: () => setHeldId(null), onOpenSession: openSession }
    : null;
  return { onOpen: (next: AgentTeamPlace) => void open(next), held };
}
