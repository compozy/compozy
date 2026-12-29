import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

import { useSession } from "./use-sessions";

/** The session whose agent asks for a permission. The name is null until the session loads. */
export function usePermissionAsker(sessionId: string, workspaceId: string) {
  const computerId = useCurrentComputerId();
  const session = useSession(sessionId);
  const sessionAgent = session.data?.agent_name?.trim() ?? "";
  const profile = session.data?.profile_name;
  const agent = useAgentIdentityView(sessionAgent, {
    workspace: workspaceId,
    profile,
    computerId,
    enabled: Boolean(sessionAgent),
  });
  return { computerId, profile, sessionAgentName: sessionAgent ? agent.label : null };
}
