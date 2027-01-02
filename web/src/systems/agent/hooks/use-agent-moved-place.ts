import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { useProfileReadScope } from "@/systems/profiles";

import { agentInstanceMoving, agentPauseCopy } from "../lib/agent-instance";
import { archivedAgentInstancesOptions } from "../lib/agent-move-query-options";
import type { AgentInstanceWirePayload, AgentPayload } from "../types";
import { useAgentInstanceInScope } from "./use-agent-instances";

export interface AgentMovedPlace {
  title: string;
  body: string;
}

/** An agent can leave and come back more than once: the last move names the present computer. */
function lastMoved(
  archived: readonly AgentInstanceWirePayload[]
): AgentInstanceWirePayload | undefined {
  return archived
    .filter(instance => Boolean(instance.moved_to_computer_id))
    .sort((a, b) => (b.owner_generation ?? 0) - (a.owner_generation ?? 0))[0];
}

/**
 * Why the editors of an agent are read-only in the project of this window: a move holds the agent,
 * or it works on another computer now. Null when the agent works here or never worked here.
 */
export function useAgentMovedPlace(
  agent: AgentPayload,
  workspace: string | null
): AgentMovedPlace | null {
  const locale = useLocale();
  const { destination } = useProfileReadScope();
  const live = useAgentInstanceInScope(agent.name, workspace);
  const archived = useQuery(
    archivedAgentInstancesOptions(
      { agent: agent.name, profile: destination, workspace: workspace ?? "" },
      live === undefined && workspace !== null
    )
  );
  if (workspace === null) return null;
  if (live) {
    return agentInstanceMoving(live)
      ? {
          title: agentPauseCopy(live, locale),
          body: m.agent_moves_panel_moving({}, { locale }),
        }
      : null;
  }
  const moved = lastMoved(archived.data ?? []);
  if (!moved) return null;
  const target = moved.moved_to_computer_name ?? "";
  const name = agent.label || agent.name;
  return {
    title: target
      ? m.agent_moves_moved({ agent: name, target }, { locale })
      : m.agent_moves_elsewhere_unknown({ agent: name }, { locale }),
    body: m.agent_moves_panel_moved({}, { locale }),
  };
}
