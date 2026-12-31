import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";
import {
  workspaceBadgeIdentity,
  type WorkspaceBadgeIdentity,
} from "@/systems/workspace/lib/workspace-badge-identity";

import { computerWorkspaceBadgeIdentity } from "./session-list-computer-filter";
import { sessionListPinnedExclusion } from "./session-list-pinned";
import {
  availableSessionListGroupBys,
  sessionListSubagentsParam,
  type SessionListGroupBy,
} from "./session-list-preferences";
import {
  sessionListSearchPopulation,
  sessionListShelfFilters,
  sessionListShelfPredicate,
  sessionListWorktree,
  type SessionListShelf,
} from "./session-list-shelf";
import {
  sessionListAncestorParams,
  sessionListFacetParams,
  sessionListFiltering,
  type SessionListFilterState,
} from "./session-list-filter";
import { folderComputerFoldKey, type SessionFoldSet } from "./session-sidebar-scope";
import type { ProjectGroupTree } from "./workspace-folders";
import type { SessionListFilters, SessionPayload } from "../types";

export const SESSION_LIST_PAGE_SIZE = 100;

/**
 * Minimum top-level threads shown per workspace/container on initial load and
 * appended per "Load more" press. Threads with many child sessions consume raw
 * catalog rows before folding, so the list continues reading until enough
 * top-level threads are visible (bounded by `SESSION_LIST_MAX_AUTO_PAGES`).
 */
export const SESSION_LIST_MIN_THREADS = 10;

/** Safety cap on automatic continuation pages per load or "Load more" press. */
export const SESSION_LIST_MAX_AUTO_PAGES = 8;

/** Shown in the toolbar while the stored `manual` sort cannot apply to what is listed. */
export function sessionListManualSortNote(locale: Locale): string {
  return m.session_list_manual_order_applies_inside_one_project_and_profile({}, { locale });
}

/** Shown when multiple computers are visible (`O3`). */
export const getSessionListManualSortMultiComputerNote =
  m.session_list_manual_order_applies_inside_one_project_and_profile_2;

/** Shown on the disabled toolbar New folder button while multiple computers are visible (`Q-G`). */
export const getSessionListNewFolderMultiComputerNote =
  m.session_list_folders_live_on_one_computer_use_the_of;

export function focusedScopeName(
  scope: DataScope | null,
  workspaces: readonly { id: string; name: string }[],
  locale: Locale
) {
  if (scope?.kind !== "project") return m.session_list_global({}, { locale });
  return (
    workspaces.find(workspace => workspace.id === scope.workspaceId)?.name ??
    m.session_list_this_project({}, { locale })
  );
}

/**
 * The groups a collapsed project folder hides. A remote computer's folders fold on their
 * computer-qualified key, as the folder headers do, so a local fold never hides a remote folder.
 */
export function hiddenProjectGroupKeys(
  tree: ProjectGroupTree | undefined,
  folderFolds: SessionFoldSet,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): string[] {
  if (!tree) return [];
  return tree.folders.flatMap(node =>
    folderFolds.has(folderComputerFoldKey(computerId, node.folder.id))
      ? node.groups.map(group => group.key)
      : []
  );
}

/**
 * The list's catalog filters: the shelf's population and the Filter's facets, which the server
 * applies before it counts and pages. The archive and a filtered list read every ancestor of
 * their rows (`ancestor_scope=thread`), so a row nests under a parent outside the list.
 */
export function sessionListGroupFiltersFor(
  search: string,
  worktreeId: string | undefined,
  shelf: SessionListShelf,
  filters: SessionListFilterState
): SessionListFilters {
  return sessionListShelfPredicate(shelf, {
    include_health: true,
    ...sessionListAncestorParams(shelf, sessionListFiltering(filters)),
    limit: SESSION_LIST_PAGE_SIZE,
    q: search,
    search_fields: "title_agent",
    subagents: sessionListSubagentsParam(search, shelf),
    worktree: sessionListWorktree(worktreeId, search),
    ...sessionListShelfFilters(shelf, filters.automation),
    ...sessionListSearchPopulation(shelf, search),
    ...sessionListPinnedExclusion(shelf),
    ...sessionListFacetParams(filters),
  });
}

/**
 * An open list still waiting on what it reads under (`pending`) reads as loading, never as empty:
 * the flat catalog, or the group facets of a grouped list, stand in for an answer not yet asked for.
 */
export function awaitingReads<C extends { loading: boolean }>(
  catalog: C | undefined,
  groupsLoading: boolean,
  pending: boolean
): { catalog: C | undefined; groupsLoading: boolean } {
  return {
    catalog: catalog ? { ...catalog, loading: catalog.loading || pending } : undefined,
    groupsLoading: groupsLoading || (pending && catalog === undefined),
  };
}

/** While a search is still debouncing, shown rows are stale and loading more waits for it. */
export function settledSearchCatalog<
  C extends { paging: boolean; placeholder: boolean; hasMore: boolean },
>(catalog: C, searchSettled: boolean): C {
  return {
    ...catalog,
    placeholder: catalog.placeholder || !searchSettled,
    paging: catalog.paging || !searchSettled,
    hasMore: searchSettled && catalog.hasMore,
  };
}

export function manualSortNote(
  sort: string,
  manualBlocked: boolean,
  multiComputer = false,
  locale: Locale = getLocale()
): string | null {
  if (sort !== "manual" || !manualBlocked) return null;
  return multiComputer
    ? getSessionListManualSortMultiComputerNote({}, { locale })
    : m.session_list_manual_order_applies_inside_one_project_and_profile({}, { locale });
}

export function newFolderUnavailableReason(
  flat: boolean,
  paired: boolean,
  breadth: { allProjects: boolean; allProfiles: boolean },
  groupBy: SessionListGroupBy,
  multiComputer = false,
  locale: Locale = getLocale()
): string | null {
  if (multiComputer) return getSessionListNewFolderMultiComputerNote({}, { locale });
  if (groupBy === "project" && breadth.allProjects) {
    return breadth.allProfiles
      ? m.session_list_project_folders_belong_to_one_profile_choose_a({}, { locale })
      : null;
  }
  if (!flat) return m.session_list_add_a_folder_from_a_groups({}, { locale });
  if (paired) return null;
  const axes = availableSessionListGroupBys(breadth).filter(option => option !== "none");
  return axes.length === 0
    ? m.session_list_folders_live_inside_one_project_and_profile({}, { locale })
    : m.session_list_folders_live_inside_one_project_and_profile_group(
        {
          value: axes.join(m.session_list_or({}, { locale })),
        },
        { locale }
      );
}

export function sessionBadgeResolver(
  workspaces: readonly { id: string; name: string }[],
  isRemote: boolean,
  locale: Locale
): (session: SessionPayload) => WorkspaceBadgeIdentity {
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  if (isRemote) {
    return (session: SessionPayload) =>
      computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, { isRemote: true });
  }
  return (session: SessionPayload) => workspaceBadgeIdentity(session.workspace_id, names, locale);
}
