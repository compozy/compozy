import type { SessionListViewModel } from "../hooks/use-session-list-view";
import { DEFAULT_SESSION_LIST_FILTERS } from "../lib/session-list-filter";

const noop = () => undefined;

/**
 * A settled, flat, single-profile session list view model for stories and
 * component tests: one project focused, created order, no groups.
 */
export function sessionListViewFixture(
  overrides: Partial<SessionListViewModel> = {}
): SessionListViewModel {
  return {
    focusedWorkspaceId: null,
    focusedScopeName: "this project",
    sort: "created",
    storedGroupBy: "none",
    groupBy: "none",
    groupByOptions: ["none"],
    sortNote: null,
    newFolderUnavailable: null,
    shelf: "active",
    setSort: noop,
    setGroupBy: noop,
    showEmptyProjects: false,
    setShowEmptyProjects: noop,
    listFilters: DEFAULT_SESSION_LIST_FILTERS,
    setListFilters: noop,
    filtering: false,
    setShelf: noop,
    groups: [],
    groupsLoading: false,
    collapsedGroupKeys: new Set(),
    toggleGroup: noop,
    foldAll: null,
    setFoldAll: noop,
    openThreadIds: [],
    groupFilters: {},
    aggregate: false,
    scopeLabel: "default",
    ownerOf: row => ({ id: row.profile_id, name: row.profile_name, archived: false }),
    selectionKey: "fixture",
    ...overrides,
  };
}

/** A settled flat catalog: one page, nothing failed or paging. */
export function sessionListCatalogFixture(
  overrides: Partial<NonNullable<SessionListViewModel["catalog"]>> = {}
): NonNullable<SessionListViewModel["catalog"]> {
  return {
    sessions: [],
    facets: undefined,
    total: undefined,
    working: undefined,
    needsYou: undefined,
    loading: false,
    placeholder: false,
    loadingMore: false,
    failed: false,
    loadMoreFailed: false,
    hasMore: false,
    paging: false,
    loadMore: noop,
    retry: noop,
    ...overrides,
  };
}
