import { createContext, use } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  AgentIdentityScopeContext,
  agentsListOptions,
  type AgentIdentityScope,
  type AgentPayload,
} from "@/systems/agent";
import { allModelsListOptions } from "@/systems/model-catalog";
import { useCurrentProfileName } from "@/systems/profiles";
import { providerListOptions } from "@/systems/providers";
import { useSelectedWorkspaceId } from "@/systems/workspace";

import {
  agentScopeKey,
  collectSessionCatalogRequirements,
  EMPTY_RUNTIME_CATALOG,
  parseAgentScopeCatalogRequirements,
  parseComputerCatalogRequirements,
  resolveAgentLayer,
  type PreloadedAgentCatalogState,
  type SessionRuntimeCatalogEntry,
} from "../lib/session-runtime-catalog-context";
import type { SessionPayload } from "../types";

export type SessionRuntimeCatalogHook = (
  computerId: ComputerId | undefined,
  options: { hasProvider: boolean; hasModel: boolean }
) => SessionRuntimeCatalogEntry;

export type SessionAgentDefaultsHook = (scope: {
  workspaceId: string | null | undefined;
  profileName: string | null | undefined;
  computerId: ComputerId | undefined;
  agentName: string;
  enabled: boolean;
}) => AgentPayload["effective_runtime"] | undefined;

function useDefaultSessionRuntimeCatalog(
  computerId: ComputerId | undefined,
  { hasProvider, hasModel }: { hasProvider: boolean; hasModel: boolean }
): SessionRuntimeCatalogEntry {
  const providers = useQuery({
    ...providerListOptions({ computerId, enabled: hasProvider }),
    subscribed: hasProvider,
  }).data?.providers;
  const models = useQuery({
    ...allModelsListOptions({ view: "all", computerId, includeStale: true, enabled: hasModel }),
    subscribed: hasModel,
  }).data?.models;
  return { providers, models };
}

function useDefaultSessionAgentDefaults({
  workspaceId,
  profileName,
  computerId,
  agentName,
  enabled,
}: {
  workspaceId: string | null | undefined;
  profileName: string | null | undefined;
  computerId: ComputerId | undefined;
  agentName: string;
  enabled: boolean;
}): AgentPayload["effective_runtime"] | undefined {
  return useQuery({
    ...agentsListOptions(workspaceId, profileName || undefined, computerId),
    enabled,
    subscribed: enabled,
    select: agents => agents.find(agent => agent.name === agentName)?.effective_runtime,
  }).data;
}

export const SessionRuntimeCatalogContext = createContext<SessionRuntimeCatalogHook>(
  useDefaultSessionRuntimeCatalog
);

export const SessionAgentDefaultsContext = createContext<SessionAgentDefaultsHook>(
  useDefaultSessionAgentDefaults
);

export const PreloadedRuntimeCatalogMapContext = createContext<
  Readonly<Record<string, SessionRuntimeCatalogEntry>>
>({});

export const PreloadedAgentCatalogMapContext = createContext<PreloadedAgentCatalogState>({
  byKey: {},
  selectedWorkspace: null,
  currentProfile: "default",
});

export function usePreloadedRuntimeCatalog(
  computerId: ComputerId | undefined
): SessionRuntimeCatalogEntry {
  const byComputer = use(PreloadedRuntimeCatalogMapContext);
  return byComputer[computerId ?? LOCAL_COMPUTER_ID] ?? EMPTY_RUNTIME_CATALOG;
}

export function usePreloadedAgentIdentityCatalog(scope: AgentIdentityScope) {
  const inherited = use(AgentIdentityScopeContext);
  const preloaded = use(PreloadedAgentCatalogMapContext);
  const enabled = scope.enabled ?? inherited.enabled ?? true;
  if (!enabled) return undefined;
  const workspace = scope.workspace !== undefined ? scope.workspace : inherited.workspace;
  const profile = scope.profile || inherited.profile || preloaded.currentProfile;
  const computerId = scope.computerId ?? inherited.computerId ?? LOCAL_COMPUTER_ID;
  const layer = resolveAgentLayer(workspace, preloaded.selectedWorkspace);
  return preloaded.byKey[agentScopeKey(computerId, layer, profile)];
}

export function usePreloadedAgentDefaults({
  workspaceId,
  profileName,
  computerId,
  agentName,
  enabled,
}: {
  workspaceId: string | null | undefined;
  profileName: string | null | undefined;
  computerId: ComputerId | undefined;
  agentName: string;
  enabled: boolean;
}): AgentPayload["effective_runtime"] | undefined {
  const preloaded = use(PreloadedAgentCatalogMapContext);
  if (!enabled) return undefined;
  const layer = resolveAgentLayer(workspaceId, preloaded.selectedWorkspace);
  const profile = profileName || preloaded.currentProfile;
  const agents = preloaded.byKey[agentScopeKey(computerId, layer, profile)];
  return agents?.find(agent => agent.name === agentName)?.effective_runtime;
}

/**
 * Deduplicates provider, model, and agent catalog queries across all sessions in a surface
 * so a 100-card board registers ~3 TanStack Query observers instead of ~500.
 */
export function useSessionCatalogMetadata(
  sessions: readonly SessionPayload[],
  includeAgentIdentity: boolean
): {
  runtimeByComputer: Readonly<Record<string, SessionRuntimeCatalogEntry>>;
  agentState: PreloadedAgentCatalogState;
} {
  const selectedWorkspace = useSelectedWorkspaceId();
  const currentProfile = useCurrentProfileName();

  const { computerKey, agentScopeKeyList } = collectSessionCatalogRequirements(
    sessions,
    selectedWorkspace,
    currentProfile,
    includeAgentIdentity
  );
  const computers = parseComputerCatalogRequirements(computerKey);
  const agentScopes = parseAgentScopeCatalogRequirements(agentScopeKeyList);

  const providerResults = useQueries({
    queries: computers.map(entry => ({
      ...providerListOptions({ computerId: entry.computerId, enabled: entry.hasProvider }),
      subscribed: entry.hasProvider,
    })),
  });
  const modelResults = useQueries({
    queries: computers.map(entry => ({
      ...allModelsListOptions({
        view: "all",
        computerId: entry.computerId,
        includeStale: true,
        enabled: entry.hasModel,
      }),
      subscribed: entry.hasModel,
    })),
  });
  const agentResults = useQueries({
    queries: agentScopes.map(entry =>
      agentsListOptions(entry.layer, entry.profile, entry.computerId)
    ),
  });

  const runtimeByComputer: Record<string, SessionRuntimeCatalogEntry> = {};
  for (let index = 0; index < computers.length; index++) {
    const entry = computers[index]!;
    runtimeByComputer[entry.computerId] = {
      providers: providerResults[index]?.data?.providers,
      models: modelResults[index]?.data?.models,
    };
  }

  const byKey: Record<string, readonly AgentPayload[] | undefined> = {};
  for (let index = 0; index < agentScopes.length; index++) {
    const entry = agentScopes[index]!;
    byKey[entry.key] = agentResults[index]?.data;
  }

  return {
    runtimeByComputer,
    agentState: { byKey, selectedWorkspace, currentProfile },
  };
}
