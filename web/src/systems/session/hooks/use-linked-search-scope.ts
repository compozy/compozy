import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { useComputers, type ComputerPayload } from "@/systems/computers";
import {
  computerWorkspacesOptions,
  type DataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

import {
  isRemoteSessionScopeDenied,
  matchRemoteWorkspaceIds,
} from "../lib/session-list-computer-filter";
import { buildTogetherComputerFilters } from "../lib/session-list-together";
import type { SessionListFilters } from "../types";
import {
  NOOP_QUERY_CLIENT,
  type SessionSearchIncompleteComputer,
  type SessionSearchResults,
  type UseSessionSearchOptions,
} from "./use-session-search";

export interface UseLinkedSearchScopeOptions {
  /** `null` while the destination is unsettled: no computer is searched. */
  readonly scope: DataScope | null;
  /** The projects of this computer. */
  readonly workspaces: readonly Pick<WorkspacePayload, "id" | "repository_key">[];
  readonly enabled?: boolean;
}

export interface LinkedSearchScope {
  readonly remote: UseSessionSearchOptions["remote"];
  /** A linked computer has a part in the search. */
  readonly linked: boolean;
  /** The projects that the search has on linked computers. `null` while one did not name them. */
  readonly projects: readonly string[] | null;
  /** A linked computer can still get a part in the search, so its result is not final. */
  readonly waiting: boolean;
  /** The computers that did not say whether they have the project, so the search leaves them out. */
  readonly unanswered: readonly SessionSearchIncompleteComputer[];
}

interface ProjectCatalog {
  readonly data?: readonly WorkspacePayload[];
  readonly isLoading: boolean;
  readonly isError: boolean;
}

interface LinkedCatalog {
  readonly computer: ComputerPayload;
  readonly catalog: ProjectCatalog;
}

const NO_CATALOG: ProjectCatalog = { isLoading: false, isError: false };
const NOTHING_LINKED: LinkedSearchScope = {
  remote: null,
  linked: false,
  projects: [],
  waiting: false,
  unanswered: [],
};

/** What one linked computer searches. `null`: it does not have the project. */
function computerFilters(
  scope: DataScope,
  repositoryKey: WorkspacePayload["repository_key"],
  { data, isLoading }: ProjectCatalog
): SessionListFilters | null {
  const { filters, emptyRemoteMatch } = buildTogetherComputerFilters(
    {
      isLocal: false,
      read: "ok",
      workspacesLoading: isLoading,
      matchedWorkspaceIds: data === undefined ? null : matchRemoteWorkspaceIds(repositoryKey, data),
    },
    scope,
    {},
    // A linked computer reads all of its own profiles.
    { all_profiles: true }
  );
  return emptyRemoteMatch ? null : filters;
}

function searchedProjects(filters: SessionListFilters, { data }: ProjectCatalog): string[] {
  const only = filters.workspace_ids && new Set(filters.workspace_ids);
  return (data ?? []).flatMap(({ id, name }) => (!only || only.has(id) ? [name] : []));
}

/**
 * A failed read is not the answer that a computer does not have the project. The list from before
 * the failure counts only when it has the project, and then the computer is in the search.
 */
function unansweredComputers(
  repositoryKey: WorkspacePayload["repository_key"],
  computers: readonly LinkedCatalog[],
  searched: ReadonlyMap<ComputerId, SessionListFilters>
): SessionSearchIncompleteComputer[] {
  // No other computer can have a project without a repository.
  if (!repositoryKey?.trim()) return [];
  return computers.flatMap(({ computer, catalog }) => {
    const failed = catalog.isError && !searched.has(computer.id);
    if (!failed || computer.status !== "connected" || isRemoteSessionScopeDenied(computer)) {
      return [];
    }
    return [{ id: computer.id, name: computer.name, index: null }];
  });
}

function linkedSearchScope(
  scope: DataScope,
  workspaces: UseLinkedSearchScopeOptions["workspaces"],
  computers: readonly LinkedCatalog[]
): LinkedSearchScope {
  const focused = scope.kind === "project" ? scope.workspaceId : undefined;
  const repositoryKey = workspaces.find(({ id }) => id === focused)?.repository_key;
  const searched = computers.flatMap(({ computer, catalog }) => {
    const filters = computerFilters(scope, repositoryKey, catalog);
    return filters === null ? [] : [{ id: computer.id, filters, catalog }];
  });
  const scopes = new Map<ComputerId, SessionListFilters>(
    searched.map(({ id, filters }) => [id, filters])
  );
  const unnamed = computers.some(
    ({ computer, catalog }) => computer.status === "connected" && catalog.data === undefined
  );
  const names = () =>
    unnamed ? null : searched.flatMap(({ filters, catalog }) => searchedProjects(filters, catalog));
  return {
    remote: computer => scopes.get(computer.id) ?? null,
    linked: scopes.size > 0,
    // User has no project to name.
    projects: scope.kind === "user" ? [] : names(),
    waiting: scope.kind === "project" && computers.some(({ catalog }) => catalog.isLoading),
    unanswered:
      scope.kind === "project" ? unansweredComputers(repositoryKey, computers, scopes) : [],
  };
}

/**
 * What a search asks of the linked computers. They follow the rule of the session list: a project
 * is the one with the same repository there, User is User, and All projects is every project.
 */
export function useLinkedSearchScope({
  scope,
  workspaces,
  enabled = true,
}: UseLinkedSearchScopeOptions): LinkedSearchScope {
  const contextClient = useContext(QueryClientContext);
  const searched = enabled ? scope : null;
  const named = searched !== null && searched.kind !== "user";
  const { enabledComputers } = useComputers({ enabled: searched !== null, passive: true });
  const catalogs = useQueries(
    {
      queries: enabledComputers.map(({ id, status }) =>
        computerWorkspacesOptions(id, named && status === "connected")
      ),
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );
  if (searched === null) return NOTHING_LINKED;
  return linkedSearchScope(
    searched,
    workspaces,
    enabledComputers.map((computer, index) => ({
      computer,
      catalog: catalogs[index] ?? NO_CATALOG,
    }))
  );
}

/** The results of a search, with what the linked computers outside it still owe. */
export function withLinkedSearchScope(
  search: SessionSearchResults,
  { waiting, unanswered }: Pick<LinkedSearchScope, "waiting" | "unanswered">
): SessionSearchResults {
  return {
    ...search,
    // No result is not final while a linked computer can still have the project.
    settled: search.settled && !waiting,
    incompleteComputers: [...search.incompleteComputers, ...unanswered],
  };
}
