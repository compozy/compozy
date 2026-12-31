import { type Locale } from "@compozy/i18n";
import type { ComputerId } from "@/lib/computer-scope";
import type { useProfileReadScope } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope } from "@/systems/workspace";

import type {
  SessionListViewModel,
  UseSessionListViewOptions,
} from "../hooks/session-list-view-types";
import type { useSessionFolders, SessionListLayout } from "../hooks/use-session-folders";
import type { useSessionGroupFolds } from "../hooks/use-session-group-folds";
import type { useSessionListContainerCatalog } from "../hooks/use-session-list-group-catalog";
import type { SessionListTotals, useSessionListGroups } from "../hooks/use-session-list-groups";
import type { useSessionListLabelRead } from "../hooks/use-session-list-label-read";
import type { SessionListNeedsYouRead } from "../hooks/use-session-list-needs-you-read";
import type { SessionListPinnedRead } from "../hooks/use-session-list-pinned-read";
import type { useSessionSidebarState } from "../hooks/use-session-sidebar-state";
import type { useSessionWindowOrder } from "../hooks/use-session-window-order";
import type { useProjectFolderGroups } from "../hooks/use-workspace-layout";
import {
  renderedAlwaysOnPlacement,
  sessionListFiltering,
  type SessionListFilterState,
} from "./session-list-filter";
import type { SessionListPair } from "./session-list-groups";
import { localMessageScopes } from "./session-list-message-scopes";
import { availableSessionListGroupBys, type SessionListGroupBy } from "./session-list-preferences";
import {
  awaitingReads,
  focusedScopeName,
  hiddenProjectGroupKeys,
  manualSortNote,
  newFolderUnavailableReason,
  sessionBadgeResolver,
} from "./session-list-view-helpers";
import type { SessionListFilters } from "../types";

function resolveViewLayoutFields(input: {
  flatLayout: boolean;
  readOnly: boolean;
  foldersLayout: SessionListLayout | undefined;
  foldersError: { retry: () => void } | undefined;
  arrangedError: { retry: () => void } | undefined;
}): Pick<SessionListViewModel, "layout" | "layoutError"> {
  if (input.flatLayout) {
    return {
      layout: input.readOnly ? undefined : input.foldersLayout,
      layoutError: input.foldersError,
    };
  }
  return { layout: undefined, layoutError: input.arrangedError };
}

export function buildSessionListViewModel(
  input: {
    options: UseSessionListViewOptions;
    preferences: ReturnType<typeof useSessionWindowOrder>;
    profile: ReturnType<typeof useProfileReadScope>;
    sidebar: ReturnType<typeof useSessionSidebarState>;
    computerId: ComputerId;
    remote: boolean;
    readOnly: boolean;
    workspaces: ReadonlyArray<{ id: string; name: string }>;
    scope: DataScope | null;
    aggregate: boolean;
    breadth: { allProjects: boolean; allProfiles: boolean };
    groupBy: SessionListGroupBy;
    flat: boolean;
    pair: SessionListPair | null;
    search: string;
    remoteSearch: string;
    setSearch: ((search: string) => void) | undefined;
    groupFilters: SessionListFilters;
    placementParams: Pick<SessionListFilters, "instance_threads">;
    listFilters: SessionListFilterState;
    grouping: ReturnType<typeof useSessionListGroups>;
    pinned: SessionListPinnedRead | undefined;
    needsYou: SessionListNeedsYouRead | undefined;
    arranged: ReturnType<typeof useProjectFolderGroups>;
    folders: ReturnType<typeof useSessionFolders>;
    awaiting: ReturnType<typeof awaitingReads<NonNullable<SessionListViewModel["catalog"]>>>;
    partitions: ReturnType<typeof useSessionListContainerCatalog>["partitions"];
    totals: SessionListTotals | undefined;
    laterCount: number | undefined;
    archivedCount: number | undefined;
    groupFolds: ReturnType<typeof useSessionGroupFolds>;
    labels: ReturnType<typeof useSessionListLabelRead>;
  },
  locale: Locale
): SessionListViewModel {
  const {
    options,
    preferences,
    profile,
    sidebar,
    computerId,
    remote,
    readOnly,
    workspaces,
    scope,
    aggregate,
    breadth,
    groupBy,
    flat,
    pair,
    search,
    remoteSearch,
    setSearch,
    groupFilters,
    placementParams,
    listFilters,
    grouping,
    pinned,
    needsYou,
    arranged,
    folders,
    awaiting,
    partitions,
    totals,
    laterCount,
    archivedCount,
    groupFolds,
    labels,
  } = input;
  const searching = remoteSearch.trim() !== "";
  const hiddenGroupKeys = new Set(
    hiddenProjectGroupKeys(arranged.projectFolders?.tree, sidebar.folderFolds, computerId)
  );
  const manualBlocked = flat && pair === null;
  const flatLayout = flat && pair !== null;
  const selectionKey = JSON.stringify([
    preferences.computerScope,
    preferences.computers,
    scope,
    profile.key,
    groupBy,
    labels.labelState.view.groupBy?.id ?? null,
  ]);

  return {
    ...(remote ? { computerId } : {}),
    ...(readOnly ? { readOnly: true } : {}),
    workspaces,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
    computers: preferences.computers,
    setComputers: preferences.setComputers,
    computerScope: preferences.computerScope,
    setComputerScope: preferences.setComputerScope,
    ...resolveViewLayoutFields({
      flatLayout,
      readOnly,
      foldersLayout: folders.layout,
      foldersError: folders.loadError,
      arrangedError: arranged.loadError,
    }),
    pair,
    projectFolders: readOnly ? undefined : arranged.projectFolders,
    worktreeId: options.worktreeId,
    catalog: awaiting.catalog,
    partitions: partitions?.pages,
    folderOf: partitions?.folderOf,
    search,
    setSearch,
    sort: preferences.sort,
    storedGroupBy: preferences.groupBy,
    groupBy,
    groupByOptions: availableSessionListGroupBys(breadth),
    sortNote: manualSortNote(preferences.sort, manualBlocked, options.multiComputer, locale),
    newFolderUnavailable: newFolderUnavailableReason(
      flat,
      pair !== null,
      breadth,
      groupBy,
      options.multiComputer,
      locale
    ),
    shelf: sidebar.shelf,
    laterCount,
    archivedCount,
    setSort: preferences.setSort,
    setGroupBy: preferences.setGroupBy,
    showEmptyProjects: sidebar.showEmptyProjects,
    setShowEmptyProjects: sidebar.setShowEmptyProjects,
    listFilters,
    // Project stays stored where it does not apply, so All projects finds it again.
    setListFilters: next =>
      sidebar.setFilters(
        breadth.allProjects && !remote ? next : { ...next, project: sidebar.filters.project }
      ),
    filtering: sessionListFiltering(listFilters) || labels.hasLabelFilters,
    setShelf: sidebar.setShelf,
    alwaysOn: preferences.alwaysOn,
    setAlwaysOn: preferences.setAlwaysOn,
    alwaysOnPlacement: renderedAlwaysOnPlacement(
      preferences.alwaysOn,
      placementParams,
      flat || labels.labelState.view.groupBy !== null
        ? awaiting.catalog?.instanceThreads
        : grouping.instanceThreads
    ),
    placementParams,
    scope,
    lens: remote ? { all_profiles: true } : profile.params,
    alwaysOnDrawers: { isOpen: groupFolds.isDrawerOpen, toggle: groupFolds.toggleDrawer },
    groups: arranged.groups,
    groupsLoading: awaiting.groupsLoading,
    groupsError: grouping.error,
    collapsedGroupKeys: {
      has: key => !searching && (groupFolds.isCollapsed(key) || hiddenGroupKeys.has(key)),
    },
    toggleGroup: key => {
      if (!searching) groupFolds.toggle(key);
    },
    foldAll: sidebar.foldAll,
    setFoldAll: sidebar.setFoldAll,
    openThreadIds: sidebar.openThreadIds,
    groupFilters,
    // A linked computer's own view is one section of a list, and the list searches once for all.
    // The search route takes no pin filter, so the Pinned shelf searches titles alone, through
    // its own `pinned=only` read.
    messageScopes:
      remote || sidebar.shelf === "pinned"
        ? undefined
        : localMessageScopes({
            scope,
            lens: profile.params,
            filters: groupFilters,
            labelView: labels.labelState.view,
            labelSources: labels.labelSources,
          }),
    aggregate,
    scopeLabel: remote ? null : profile.scopeLabel,
    focusedWorkspaceId: scope ? workspaceSelectorOrAll(scope) : null,
    allProjects: breadth.allProjects,
    focusedScopeName: focusedScopeName(scope, workspaces, locale),
    ownerOf: profile.ownerOf,
    badgeOf: breadth.allProjects ? sessionBadgeResolver(workspaces, remote, locale) : undefined,
    selectionKey,
    totals,
    pinned,
    needsYou,
    labelView: labels.labelState.view,
    setLabelView: labels.labelState.setView,
    clearLabelFilters: labels.labelState.clearFilters,
    toggleLabelFold: labels.labelState.toggleFold,
    labelSources: labels.labelSources,
    labelCompiled: labels.mainCompiled,
  };
}
