import { use } from "react";

import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  agentInstanceBinding,
  agentReserveFixedByConfig,
  agentReserveRoutes,
  isAgentReadOnly,
  useAgents,
} from "@/systems/agent";
import type { SessionPayload, SessionQuotaWait } from "@/systems/session";
import { sessionWorkspacePath } from "@/systems/session/adapters/session-workspace-path";
import { sessionComputerOf } from "@/systems/session/lib/session-row-ref";

import { OsShellContext } from "../../../contexts/os-shell-context";

/**
 * Opens the agent page, which holds its reserve models. `undefined` when a model there cannot help
 * this session: the agent has a list, nobody can edit it here, or the person selected the model of
 * the session, and the daemon keeps that model.
 */
export function useAddReserveModel(
  session: SessionPayload,
  wait: SessionQuotaWait,
  readOnly: boolean
): (() => void) | undefined {
  const shell = use(OsShellContext);
  // The agent pages read only the agents of this computer.
  const possible =
    shell !== null &&
    !readOnly &&
    !wait.all_limited &&
    !session.runtime.selected?.model &&
    !isRemoteComputerId(sessionComputerOf(session));
  const agents = useAgents(sessionWorkspacePath(session.workspace_id ?? ""), {
    enabled: possible,
    profile: session.profile_name,
  });
  const agent = agents.data?.find(({ name }) => name === session.agent_name);

  if (!possible || !agent?.definition_digest || isAgentReadOnly(agent)) return undefined;
  if (agentReserveFixedByConfig(agent) || agentReserveRoutes(agent).length > 0) return undefined;
  return () =>
    void shell.coordinator.userOpen({
      app: "agents",
      route: {
        pathname: `/agents/${encodeURIComponent(agent.name)}`,
        search: agentInstanceBinding({
          workspace_id: session.workspace_id ?? "",
          profile_name: session.profile_name ?? "",
        }),
      },
    });
}
