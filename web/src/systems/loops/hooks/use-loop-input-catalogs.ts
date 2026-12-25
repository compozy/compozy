import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { createContext, useContext, useEffect } from "react";

import { useAgents } from "@/systems/agent";
import { useRuntimeModelCatalog } from "@/systems/model-catalog";
import type { RuntimeProviderOption } from "@/systems/runtime";
import { useSkills } from "@/systems/skill";
import { useVaultSecrets } from "@/systems/vault";
import {
  useWorkspace,
  useWorkspaces,
  useWorktrees,
  workspaceProviderToOption,
} from "@/systems/workspace";

import type {
  LoopEntityCatalog,
  LoopEntityOption,
  LoopInputCatalogNeeds,
  LoopInputCatalogs,
} from "../lib/loop-input-catalogs";
import { useLoops } from "./use-loops";

const EMPTY_ENTITY_CATALOG: LoopEntityCatalog = {
  options: [],
  loading: false,
  error: null,
};

const EMPTY_CATALOGS: LoopInputCatalogs = {
  sessionWorkspaceId: "",
  agents: [],
  agentLoading: false,
  agentError: null,
  entities: {
    skill: EMPTY_ENTITY_CATALOG,
    loop: EMPTY_ENTITY_CATALOG,
    worktree: EMPTY_ENTITY_CATALOG,
    session: EMPTY_ENTITY_CATALOG,
    workspace: EMPTY_ENTITY_CATALOG,
    secret: EMPTY_ENTITY_CATALOG,
  },
  worktrees: [],
  runtimeProviders: [],
  runtimeModels: [],
  runtimeLoading: false,
  runtimeError: null,
  refreshRuntime: () => undefined,
  refreshingRuntime: false,
};

export const LoopInputCatalogContext = createContext<LoopInputCatalogs>(EMPTY_CATALOGS);

function errorMessage(error: unknown, fallback: string): string | null {
  if (!error) return null;
  if (error instanceof Error && error.message.trim() !== "") return error.message;
  return fallback;
}

function catalog(
  options: readonly LoopEntityOption[],
  loading: boolean,
  error: unknown,
  fallback: string
): LoopEntityCatalog {
  return { options, loading, error: errorMessage(error, fallback) };
}

export function useLoopInputCatalogValue(
  workspaceId: string,
  needs: LoopInputCatalogNeeds
): LoopInputCatalogs {
  const locale = useLocale();

  const agentsQuery = useAgents(workspaceId, { enabled: needs.entities.has("agent") });
  const skillsQuery = useSkills(workspaceId, needs.entities.has("skill"));
  const loopsQuery = useLoops(
    workspaceId,
    { limit: 100, sort: "name" },
    needs.entities.has("loop")
  );
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = loopsQuery;

  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) {
      void fetchNextPage();
    }
  }, [fetchNextPage, hasNextPage, isFetchingNextPage]);
  const worktreesQuery = useWorktrees(workspaceId, {
    enabled: needs.entities.has("worktree"),
  });
  const workspacesQuery = useWorkspaces({ enabled: needs.entities.has("workspace") });
  const secretsQuery = useVaultSecrets({}, { enabled: needs.entities.has("secret") });
  const workspaceQuery = useWorkspace(workspaceId, { enabled: needs.runtime });

  const runtimeProviders: RuntimeProviderOption[] = (workspaceQuery.data?.providers ?? []).map(
    workspaceProviderToOption
  );
  const runtimeCatalog = useRuntimeModelCatalog(runtimeProviders, {
    enabled: needs.runtime && runtimeProviders.length > 0,
  });
  const worktrees = worktreesQuery.data?.worktrees ?? [];

  return {
    sessionWorkspaceId: workspaceId,
    agents: agentsQuery.data ?? [],
    agentLoading: agentsQuery.isLoading,
    agentError: errorMessage(agentsQuery.error, m.loops_unable_to_load_agents({}, { locale })),
    entities: {
      skill: catalog(
        (skillsQuery.data ?? []).map(skill => ({
          value: skill.name,
          label: skill.name,
          detail: skill.source,
        })),
        skillsQuery.isLoading,
        skillsQuery.error,
        m.loops_unable_to_load_skills({}, { locale })
      ),
      loop: catalog(
        loopsQuery.loops.map(loop => ({ value: loop.name, label: loop.name })),
        loopsQuery.isLoading,
        loopsQuery.error,
        m.loops_unable_to_load_loops({}, { locale })
      ),
      worktree: catalog(
        worktrees.map(worktree => ({
          value: worktree.id,
          label: worktree.name,
          detail: worktree.branch,
        })),
        worktreesQuery.isLoading,
        worktreesQuery.error,
        m.loops_unable_to_load_worktrees({}, { locale })
      ),
      session: EMPTY_ENTITY_CATALOG,
      workspace: catalog(
        (workspacesQuery.data ?? []).map(workspace => ({
          value: workspace.id,
          label: workspace.name,
          detail: workspace.root_dir,
        })),
        workspacesQuery.isLoading,
        workspacesQuery.error,
        m.loops_unable_to_load_workspaces({}, { locale })
      ),
      secret: catalog(
        (secretsQuery.data ?? []).map(secret => ({
          value: secret.ref,
          label: secret.ref,
          detail: secret.namespace,
        })),
        secretsQuery.isLoading,
        secretsQuery.error,
        m.loops_unable_to_load_secret_references({}, { locale })
      ),
    },
    worktrees,
    runtimeProviders,
    runtimeModels: runtimeCatalog.models,
    runtimeLoading: workspaceQuery.isLoading || runtimeCatalog.loading,
    runtimeError:
      errorMessage(
        workspaceQuery.error,
        m.loops_unable_to_load_runtime_providers({}, { locale })
      ) ?? runtimeCatalog.error,
    refreshRuntime: runtimeCatalog.refresh,
    refreshingRuntime: runtimeCatalog.refreshing,
  };
}

export function useLoopInputCatalogs(): LoopInputCatalogs {
  return useContext(LoopInputCatalogContext);
}
