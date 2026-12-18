import { createContext, use } from "react";

import {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
} from "@/systems/agent/lib/agent-identity-context";
import { humanizeAgentSlug } from "@/systems/agent/lib/agent-identity";
import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";

/** What the Model filter lists: the providers and models the runtime selector lists. */
export interface SessionListModelCatalog {
  providers: readonly RuntimeProviderOption[];
  models: readonly RuntimeModelOption[];
}

/**
 * The hook that reads the Model filter's catalog. The app reads the configured providers and
 * their models, as every runtime selector does; a prototype supplies fixtures, so its views stay
 * network-free. Only an open Model picker or a Model chip reads it.
 */
export const SessionListModelCatalogContext = createContext<(() => SessionListModelCatalog) | null>(
  null
);

export function useSessionListModelCatalog(): SessionListModelCatalog {
  const useCatalog = use(SessionListModelCatalogContext);
  if (!useCatalog) throw new Error("The model filter requires a catalog provider.");
  return useCatalog();
}

export interface SessionListAgentOption {
  name: string;
  label: string;
}

/** The Agent filter's choices: the agent definitions the list's rows already name. */
export function useSessionListAgentOptions(): SessionListAgentOption[] {
  const useCatalog = use(AgentIdentityCatalogContext);
  const agents = useCatalog({ ...use(AgentIdentityScopeContext) }) ?? [];
  const seen = new Set<string>();
  return agents.flatMap(agent => {
    if (seen.has(agent.name)) return [];
    seen.add(agent.name);
    return [{ name: agent.name, label: agent.label?.trim() || humanizeAgentSlug(agent.name) }];
  });
}
