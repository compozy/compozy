import { useSelector } from "@xstate/store-react";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useActiveWorkspace } from "@/systems/workspace";

import {
  effectiveSessionListFilters,
  type SessionListFilterState,
} from "../lib/session-list-filter";
import { sessionWindowFilterParams, sessionWindowSearchStore } from "../lib/session-window-search";
import { useSessionListAgentOptions } from "./use-session-list-filter-sources";
import { useSessionSidebarState } from "./use-session-sidebar-state";
import { useSessionWindowOrder } from "./use-session-window-order";

/** The search text that the list, the board and the map of this window share. */
export function useSessionWindowSearch() {
  const scopeId = useWorktreeScopeId();
  const search = useSelector(
    sessionWindowSearchStore,
    ({ context }) => context.byScope[scopeId] ?? ""
  );
  return {
    search,
    setSearch: (next: string) =>
      sessionWindowSearchStore.trigger.searchChanged({ scopeId, search: next }),
  };
}

/**
 * The Filter and the search of this window, for the views that are not the list. The head of a
 * window is outside its scope, so call this in the body and give the controls their values.
 */
export function useSessionWindowFilters() {
  const agents = useSessionListAgentOptions();
  const { dataScope, registeredWorkspaces } = useActiveWorkspace();
  const sidebar = useSessionSidebarState();
  const { search, setSearch } = useSessionWindowSearch();
  const { computerScope } = useSessionWindowOrder();
  // The Project filter names projects of this computer.
  const oneRemote = computerScope !== "all" && isRemoteComputerId(computerScope);
  const allProjects = dataScope?.kind === "all" && !oneRemote;
  const filters = effectiveSessionListFilters(sidebar.filters, { allProjects });
  return {
    filters,
    // Project stays stored where it does not apply, so All projects finds it again.
    setFilters: (next: SessionListFilterState) =>
      sidebar.setFilters(allProjects ? next : { ...next, project: sidebar.filters.project }),
    search,
    setSearch,
    /** The choices of the Project filter. Null where it does not apply. */
    projects: allProjects ? registeredWorkspaces : null,
    agents,
    /** The query parameters of all of them. */
    params: sessionWindowFilterParams(filters, search),
  };
}

export type SessionWindowFilters = ReturnType<typeof useSessionWindowFilters>;
