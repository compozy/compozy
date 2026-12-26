import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { toast } from "@compozy/ui";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { createAgent, deleteAgent, duplicateAgent, updateAgent } from "../adapters/agent-api";
import {
  agentAggregateOptions,
  agentCatalogOptions,
  agentsListOptions,
  agentDetailOptions,
} from "../lib/query-options";
import { agentKeys } from "../lib/query-keys";
import {
  agentCatalogPage,
  flattenAgentAggregatePages,
  flattenAgentCatalogPages,
} from "../lib/agent-catalog-query";
import type {
  AgentCatalogStableFilter,
  AgentPayload,
  AgentResponse,
  CreateAgentParams,
  DeleteAgentResponse,
  DuplicateAgentParams,
  UpdateAgentParams,
} from "../types";
import type { ComputerId } from "@/lib/computer-scope";
import { settingsKeys } from "@/systems/settings";
import { workspaceKeys } from "@/systems/workspace";
import { useProfileReadScope } from "@/systems/profiles";

interface UseAgentsOptions {
  enabled?: boolean;
  /** Reads another profile's definitions, e.g. the New session Profile picker's choice. */
  profile?: string;
  /** Reads a remote computer's agent list via `/c/{computerId}` (U4 Run on). */
  computerId?: ComputerId;
}

function invalidateAgentCollectionQueries(
  queryClient: ReturnType<typeof useQueryClient>,
  settledError: unknown,
  workspace?: string | null
): void {
  // Callers attach onError for UX; settlement still refreshes lists after any outcome.
  void queryClient.invalidateQueries({ queryKey: agentKeys.lists() });
  void queryClient.invalidateQueries({ queryKey: agentKeys.catalogs() });
  if (workspace) {
    void queryClient.invalidateQueries({ queryKey: workspaceKeys.detail(workspace) });
    void queryClient.invalidateQueries({ queryKey: settingsKeys.projectDeclarationsRoot() });
  }
  if (settledError) return;
}

export function useAgents(workspace?: string | null, options: UseAgentsOptions = {}) {
  const { destination } = useProfileReadScope();
  return useQuery({
    ...agentsListOptions(workspace, options.profile ?? destination, options.computerId),
    enabled: options.enabled ?? true,
  });
}

export function useAgentCatalog(
  workspace: string,
  filters: AgentCatalogStableFilter = {},
  options: UseAgentsOptions = {}
) {
  const { destination } = useProfileReadScope();
  const query = useInfiniteQuery({
    ...agentCatalogOptions(workspace, { ...filters, profile: destination }),
    enabled: options.enabled ?? true,
  });
  const firstPage = agentCatalogPage(query.data);
  return {
    ...query,
    agents: flattenAgentCatalogPages(query.data),
    facets: firstPage?.facets,
    sessionsAvailable: firstPage?.sessions_available ?? false,
    total: firstPage?.page.total ?? 0,
  };
}

/**
 * The All projects catalog: User agents plus every project's, one row per
 * `(workspace_id, name)` for the acting profile, with the same envelope as the
 * project catalog.
 */
export function useAgentAggregate(
  workspaceIds: readonly string[],
  filters: AgentCatalogStableFilter = {},
  options: UseAgentsOptions = {}
) {
  const { destination } = useProfileReadScope();
  const query = useInfiniteQuery({
    ...agentAggregateOptions(workspaceIds, { ...filters, profile: destination }),
    enabled: options.enabled ?? true,
  });
  const firstPage = agentCatalogPage(query.data);
  return {
    ...query,
    agents: flattenAgentAggregatePages(query.data),
    facets: firstPage?.facets,
    sessionsAvailable: firstPage?.sessions_available ?? false,
    total: firstPage?.page.total ?? 0,
  };
}

export function useAgent(name: string, workspace?: string | null) {
  const { destination } = useProfileReadScope();
  return useQuery(agentDetailOptions(name, workspace, destination));
}

function savedAgent(result: AgentResponse) {
  if (result.warning_codes?.includes("project_agent_approval_failed")) {
    toast.warning(m.agent_project_approval_failed({}, { locale: getLocale() }));
  }
  return result.agent;
}

export interface CreateAgentVariables {
  params: CreateAgentParams;
  profile: string;
}

export function useCreateAgent() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ params, profile }: CreateAgentVariables) =>
      createAgent(params, undefined, profile).then(savedAgent),
    onSuccess: (agent, { params, profile }) => {
      const workspace = params.scope === "workspace" ? params.workspace : null;
      queryClient.setQueryData<AgentPayload>(
        agentKeys.detail(agent.name, workspace, profile),
        agent
      );
    },
    onSettled: (_agent, error, { params }) => {
      invalidateAgentCollectionQueries(
        queryClient,
        error,
        params?.scope === "workspace" ? params.workspace : null
      );
    },
  });
}

export interface UpdateAgentVariables {
  name: string;
  profile: string;
  params: UpdateAgentParams;
  /**
   * Workspace key used by `useAgent` for this view.
   * Must match the read key even when the winning agent is global
   * (`params.workspace` omitted/null) so success writes do not miss the cache.
   */
  cacheWorkspace: string | null;
}

export function useUpdateAgent() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ name, params, profile }: UpdateAgentVariables) =>
      updateAgent(name, params, undefined, profile).then(savedAgent),
    onSuccess: (agent, variables) => {
      // Write only the exact detail key for this view — never broadcast to all
      // same-name workspace caches, and never fall back to params.workspace
      // (null for global winners viewed under an active workspace).
      queryClient.setQueryData<AgentPayload>(
        agentKeys.detail(agent.name, variables.cacheWorkspace, variables.profile),
        agent
      );
    },
    onSettled: (_agent, error, variables) => {
      invalidateAgentCollectionQueries(queryClient, error, variables?.cacheWorkspace);
    },
  });
}

export interface DeleteAgentVariables {
  name: string;
  profile: string;
  workspace?: string | null;
}

export function useDeleteAgent() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ name, workspace, profile }: DeleteAgentVariables) =>
      deleteAgent(name, workspace, undefined, profile),
    onSuccess: (_result: DeleteAgentResponse, variables) => {
      const workspace = variables.workspace ?? null;
      queryClient.removeQueries({
        queryKey: agentKeys.detail(variables.name, workspace, variables.profile),
      });
    },
    onSettled: (_result, error, variables) => {
      invalidateAgentCollectionQueries(queryClient, error, variables?.workspace);
    },
  });
}

export interface DuplicateAgentVariables {
  sourceName: string;
  profile: string;
  params: DuplicateAgentParams;
}

export function useDuplicateAgent() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ sourceName, params, profile }: DuplicateAgentVariables) =>
      duplicateAgent(sourceName, params, undefined, profile).then(savedAgent),
    onSuccess: (agent, variables) => {
      const workspace =
        variables.params.scope === "workspace" ? (variables.params.workspace ?? null) : null;
      queryClient.setQueryData<AgentPayload>(
        agentKeys.detail(agent.name, workspace, variables.profile),
        agent
      );
    },
    onSettled: (_agent, error, variables) => {
      invalidateAgentCollectionQueries(
        queryClient,
        error,
        variables?.params.scope === "workspace" ? variables.params.workspace : null
      );
    },
  });
}
