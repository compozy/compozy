import { useAgentName } from "@/features/agents/session-agent-face";

import type { TitledRouteParams } from "./session-sheet-routes";

/** The title that the route got. An always-on agent has the name that the user gave it. */
export function useRouteTitle(params: TitledRouteParams): string | undefined {
  const { computer: computerId, workspace: workspaceId, agent: agentName = "", title } = params;
  const name = useAgentName({ computerId, workspaceId, agentName });
  return agentName ? name : title;
}
