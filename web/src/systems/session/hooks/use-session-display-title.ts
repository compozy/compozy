// The hook's own module, as the session rows import it: barrel mocks of `@/systems/agent` in
// window and shell suites then leave the title intact.
import {
  useAgentIdentityResolverView,
  useAgentIdentityView,
} from "@/systems/agent/hooks/use-agent-identity-view";
import type { AgentIdentityScope } from "@/systems/agent/lib/agent-identity-context";

import {
  getSessionDisplayTitle,
  sessionTitleNamesAgent,
  type SessionAgentLabelOf,
} from "../lib/session-display-title";

type TitledSession = Parameters<typeof getSessionDisplayTitle>[0] & {
  workspace_id?: string | null;
  profile_name?: string | null;
};

/** The catalog label of a known agent; an unknown one keeps its raw name in the title. */
function knownLabel(identity: { known: boolean; label: string }): string | null {
  return identity.known ? identity.label : null;
}

/**
 * One session's display title, with the agent's display label read from the catalog of the
 * session's own workspace and profile. Untitled agent-started sessions name `Alice`, not
 * `my_orchestrator` (#2066).
 */
export function useSessionDisplayTitle(session: TitledSession): string {
  const agentName = session.agent_name?.trim() ?? "";
  const identity = useAgentIdentityView(agentName, {
    enabled: sessionTitleNamesAgent(session),
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  return getSessionDisplayTitle(session, () => knownLabel(identity));
}

/** The agent-label lookup that list, menu, and toast titles share for many sessions at once. */
export function useSessionAgentLabelOf(scope: AgentIdentityScope = {}): SessionAgentLabelOf {
  const identityOf = useAgentIdentityResolverView(scope);
  return agentName => knownLabel(identityOf(agentName));
}

/** `getSessionDisplayTitle` bound to the catalog, for titles built inside callbacks and lists. */
export function useSessionTitleOf(
  scope: AgentIdentityScope = {}
): (session: Parameters<typeof getSessionDisplayTitle>[0]) => string {
  const agentLabelOf = useSessionAgentLabelOf(scope);
  return session => getSessionDisplayTitle(session, agentLabelOf);
}
