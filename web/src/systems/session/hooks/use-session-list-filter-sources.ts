import { createContext, use } from "react";

import {
  AgentIdentityCatalogContext,
  AgentIdentityScopeContext,
  humanizeAgentSlug,
} from "@/systems/agent";
import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";
import { useSettingsRuntimeCatalog } from "@/systems/settings";

/** What the Model filter lists: the providers and models the runtime selector lists. */
export interface SessionListModelCatalog {
  providers: readonly RuntimeProviderOption[];
  models: readonly RuntimeModelOption[];
}

function useLiveModelCatalog(): SessionListModelCatalog {
  const catalog = useSettingsRuntimeCatalog();
  return { providers: catalog.providers, models: catalog.models };
}

/**
 * The hook that reads the Model filter's catalog. The app reads the configured providers and
 * their models, as every runtime selector does; a prototype supplies fixtures, so its views stay
 * network-free. Only an open Model picker or a Model chip reads it.
 */
export const SessionListModelCatalogContext =
  createContext<() => SessionListModelCatalog>(useLiveModelCatalog);

export function useSessionListModelCatalog(): SessionListModelCatalog {
  const useCatalog = use(SessionListModelCatalogContext);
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
