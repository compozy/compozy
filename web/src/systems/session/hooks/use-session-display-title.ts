import { sessionTitleNamesAgent, type SessionAgentLabelOf } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { use } from "react";

// Deep imports keep this hook off the agent barrel, which re-exports data hooks. Session views and
// their prototypes use it, and the prototype network guard rejects the barrel's query imports.
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { resolveAgentIdentity, type AgentIdentitySource } from "@/systems/agent/lib/agent-identity";
import {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
  type AgentIdentityScope,
} from "@/systems/agent/lib/agent-identity-context";

import { getSessionDisplayTitle } from "../lib/session-display-title";

type TitledSession = Parameters<typeof getSessionDisplayTitle>[0] & {
  workspace_id?: string | null;
  profile_name?: string | null;
  computerId?: ComputerId;
};

/** The catalog label of a known agent; an unknown one keeps its raw name in the title. */
function knownLabel(identity: { known: boolean; label: string }): string | null {
  return identity.known ? identity.label : null;
}

const noAgentLabel: SessionAgentLabelOf = () => null;
const LOOKUPS = new WeakMap<readonly AgentIdentitySource[], SessionAgentLabelOf>();

/** One lookup per catalog read, so caches keyed on it hold while the catalog is unchanged. */
function agentLabelLookup(agents: readonly AgentIdentitySource[] | undefined): SessionAgentLabelOf {
  if (!agents) return noAgentLabel;
  let lookup = LOOKUPS.get(agents);
  if (!lookup) {
    lookup = agentName => knownLabel(resolveAgentIdentity(agentName, agents));
    LOOKUPS.set(agents, lookup);
  }
  return lookup;
}

/**
 * One session's display title, with the agent's display label read from the catalog of the
 * session's own workspace and profile. Untitled agent-started sessions name `Alice`, not
 * `my_orchestrator` (#2066).
 */
export function useSessionDisplayTitle(session: TitledSession): string {
  const locale = useLocale();
  const agentName = session.agent_name?.trim() ?? "";
  const identity = useAgentIdentityView(agentName, {
    enabled: sessionTitleNamesAgent(session),
    ...(session.computerId ? { computerId: session.computerId } : {}),
    workspace: isRemoteComputerId(session.computerId)
      ? (session.workspace_id ?? null)
      : session.workspace_id,
    profile: session.profile_name,
  });
  return getSessionDisplayTitle(session, () => knownLabel(identity), locale);
}

/**
 * The agent-label lookup that list, menu, and toast titles share for many sessions at once. It
 * reads one catalog, the surface's scope, like the agent labels those surfaces already show.
 */
export function useSessionAgentLabelOf(scope: AgentIdentityScope = {}): SessionAgentLabelOf {
  const useCatalog = use(AgentIdentityCatalogContext);
  return agentLabelLookup(useCatalog({ ...use(AgentIdentityScopeContext), ...scope }));
}

/** `getSessionDisplayTitle` bound to the catalog, for titles built inside callbacks and lists. */
export function useSessionTitleOf(
  scope: AgentIdentityScope = {}
): (session: Parameters<typeof getSessionDisplayTitle>[0]) => string {
  const locale = useLocale();
  const agentLabelOf = useSessionAgentLabelOf(scope);
  return session => getSessionDisplayTitle(session, agentLabelOf, locale);
}
