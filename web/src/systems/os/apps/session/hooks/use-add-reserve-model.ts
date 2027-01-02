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
import type { SessionQuotaWaitNoticeProps } from "@/systems/session/components/session-quota-wait-notice";
import { sessionWorkspacePath } from "@/systems/session/adapters/session-workspace-path";
import { sessionComputerOf } from "@/systems/session/lib/session-row-ref";

import { OsShellContext } from "../../../contexts/os-shell-context";

const RESERVE_DOCS_URL = "https://compozy.com/docs/agents/definitions#fallback-chain";

type ReserveModelAction = Pick<SessionQuotaWaitNoticeProps, "onAddReserveModel" | "reserveDocsUrl">;

const NO_ACTION: ReserveModelAction = {};

/**
 * The way to a first reserve model: the agent page that holds the list, or the docs when that page
 * cannot change it. Empty when a list cannot help this session: the agent has one, or the person
 * selected the model of the session, and the daemon keeps that model.
 */
export function useAddReserveModel(
  session: SessionPayload,
  wait: SessionQuotaWait,
  readOnly: boolean
): ReserveModelAction {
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

  if (!possible || !agent?.definition_digest) return NO_ACTION;
  if (agentReserveRoutes(agent).length > 0) return NO_ACTION;
  if (isAgentReadOnly(agent) || agentReserveFixedByConfig(agent)) {
    return { reserveDocsUrl: RESERVE_DOCS_URL };
  }
  const onAddReserveModel = () =>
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
  return { onAddReserveModel };
}
