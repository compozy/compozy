import { useState } from "react";
import type { SessionListTopTab } from "../lib/session-list-needs-you";
import { useLocale } from "@compozy/i18n/react";
import { useDebouncedInput } from "@/hooks/use-debounced-input";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import { sessionListPair, type SessionListPair } from "../lib/session-list-groups";
import { effectiveSessionListGroupBy } from "../lib/session-list-preferences";
import { buildSessionListViewModel } from "../lib/session-list-view-builder";
import {
  awaitingReads,
  sessionListManualSortNote,
  sessionListGroupFiltersFor,
  settledSearchCatalog,
} from "../lib/session-list-view-helpers";
import { sessionListShelfReadsRows } from "../lib/session-list-shelf";
import {
  effectiveSessionListFilters,
  sessionListFacetParams,
  sessionListPlacementParams,
  sessionListPlacementSuspended,
} from "../lib/session-list-filter";
import type { SessionListFilters } from "../types";
import type { SessionListViewModel, UseSessionListViewOptions } from "./session-list-view-types";

import { useSessionListContainerCatalog } from "./use-session-list-group-catalog";
import { useSessionFolders } from "./use-session-folders";
import {
  useSessionListGroups,
  useSessionListArchivedCount,
  useSessionListLaterCount,
  useSessionListTotals,
} from "./use-session-list-groups";
import { useSessionGroupFolds } from "./use-session-group-folds";
import { useSessionListNeedsYouRead } from "./use-session-list-needs-you-read";
import { useSessionListPinnedRead } from "./use-session-list-pinned-read";
import { useSessionSidebarState } from "./use-session-sidebar-state";
import { useSessionListLabelRead } from "./use-session-list-label-read";
import { useSessionWindowSearch } from "./use-session-window-filters";
import { useSessionWindowOrder } from "./use-session-window-order";
import { useProjectFolderGroups } from "./use-workspace-layout";

export { sessionListManualSortNote };
export type { SessionListTotals } from "./use-session-list-groups";
export type { SessionListNeedsYouRead } from "./use-session-list-needs-you-read";
export type { SessionListPinnedRead } from "./use-session-list-pinned-read";
export type { SessionListViewModel, UseSessionListViewOptions } from "./session-list-view-types";

function listReadAxes(
  options: UseSessionListViewOptions,
  localWorkspaces: ReturnType<typeof useActiveWorkspace>["registeredWorkspaces"],
  dataScope: DataScope | null,
  profile: ReturnType<typeof useProfileReadScope>,
  preferences: ReturnType<typeof useSessionWindowOrder>
) {
  const computerId = options.computerId ?? LOCAL_COMPUTER_ID;
  const remote = isRemoteComputerId(computerId);
  const workspaces = options.workspaces ?? localWorkspaces;
  const readOnly = options.readOnly === true;
  const enabled = options.enabled ?? true;
  const scope = options.scope === undefined ? dataScope : options.scope;

  // Remote computers always read all of their own profiles (Q4).
  const lens: ProfileScopeParams = remote ? { all_profiles: true } : profile.params;
  const aggregate = remote ? true : profile.aggregate;
  const breadth = { allProjects: scope?.kind === "all", allProfiles: aggregate };
  const groupBy = effectiveSessionListGroupBy(preferences.groupBy, breadth);
  const flat = groupBy === "none";
  const pair = sessionListPair(scope, lens, remote ? computerId : undefined);

  return {
    computerId,
    remote,
    workspaces,
    readOnly,
    enabled,
    scope,
    lens,
    aggregate,
    breadth,
    groupBy,
    flat,
    pair,
  };
}

/** The session folders of the one pair a flat, writable list reads. */
function sessionFoldersInput(
  axes: {
    pair: SessionListPair | null;
    remote: boolean;
    enabled: boolean;
    flat: boolean;
    readOnly: boolean;
    computerId: ComputerId;
  },
  destinationProfile: string
) {
  const { pair, remote, enabled, flat, readOnly, computerId } = axes;
  return {
    workspaceId: pair?.workspaceId ?? null,
    profile: pair?.profile ?? (remote ? "" : destinationProfile),
    enabled: enabled && flat && pair !== null && !readOnly,
    computerId,
  };
}

function resolveSessionListReadParams(input: {
  axes: ReturnType<typeof listReadAxes>;
  options: UseSessionListViewOptions;
  labels: ReturnType<typeof useSessionListLabelRead>;
  shelf: ReturnType<typeof useSessionSidebarState>["shelf"];
  filterParams: SessionListFilters;
  groupFilters: SessionListFilters;
}) {
  const { axes, options, labels, shelf, filterParams, groupFilters } = input;
  const effectiveFilterParams = labels.mergeMainFilters(filterParams);
  const effectiveGroupFilters = labels.mergeMainFilters(groupFilters);
  const effectivePinnedFilters = labels.mergePinnedFilters(groupFilters);
  const effectiveLens: ProfileScopeParams =
    labels.hasLabelConstraint && labels.resolvedProfile
      ? { profile: labels.resolvedProfile }
      : axes.lens;
  const multiProfileLabel = {
    enabled: labels.isMultiProfileLabelRead,
    labelView: labels.labelState.view,
    labelSources: labels.labelSources,
  };
  const labelReadEnabled = !labels.mainCompiled.blockedByCatalog && !labels.mainCompiled.impossible;
  const listed = sessionListShelfReadsRows(axes.enabled && labelReadEnabled, shelf);
  const pinnedEnabled =
    axes.enabled &&
    options.includePinned !== false &&
    !labels.pinnedCompiled.blockedByCatalog &&
    !labels.pinnedCompiled.impossible;
  const hasLabelGrouping = labels.labelState.view.groupBy !== null;
  return {
    effectiveFilterParams,
    effectiveGroupFilters,
    effectivePinnedFilters,
    effectiveLens,
    multiProfileLabel,
    labelReadEnabled,
    listed,
    pinnedEnabled,
    hasLabelGrouping,
    remoteComputerId: axes.remote ? axes.computerId : undefined,
    pending: options.pending === true,
  };
}

/** The search of the caller, of the window, or of this list alone. */
function useListSearch({ search, sharesSearch }: UseSessionListViewOptions) {
  const shared = useSessionWindowSearch();
  const { draftValue, committedValue, setDraftValue } = useDebouncedInput({
    externalValue: sharesSearch ? shared.search : "",
    onCommit: sharesSearch ? shared.setSearch : () => undefined,
  });
  if (search !== undefined) return { search, remoteSearch: search, setSearch: undefined };
  return { search: draftValue, remoteSearch: committedValue, setSearch: setDraftValue };
}

/**
 * View model behind every session list: the topbar breadth and profile lens,
 * the window's order and grouping (shared with its Kanban), and either one flat catalog or
 * facets-driven groups (ADR-004).
 */
export function useSessionListView(options: UseSessionListViewOptions = {}): SessionListViewModel {
  const locale = useLocale();

  const preferences = useSessionWindowOrder();
  const { registeredWorkspaces: localWorkspaces, dataScope } = useActiveWorkspace();
  const profile = useProfileReadScope();
  const sidebar = useSessionSidebarState();
  const { search, remoteSearch, setSearch } = useListSearch(options);
  const axes = listReadAxes(options, localWorkspaces, dataScope, profile, preferences);
  const {
    computerId,
    remote,
    workspaces,
    readOnly,
    enabled,
    scope,
    lens,
    aggregate,
    breadth,
    groupBy,
    flat,
    pair,
  } = axes;
  const shelf = sidebar.shelf;
  const listFilters = effectiveSessionListFilters(sidebar.filters, {
    allProjects: breadth.allProjects && !remote,
  });
  const showAutomation = listFilters.automation;
  const filterParams = sessionListFacetParams(listFilters);
  const groupFilters = sessionListGroupFiltersFor(
    remoteSearch,
    options.worktreeId,
    shelf,
    listFilters
  );
  const labels = useSessionListLabelRead({
    computerScope: preferences.computerScope,
    profileKey: profile.key,
    computerId,
    lens,
    aggregate,
    enabled,
    labelSourcesOverride: options.labelSourcesOverride,
  });
  const read = resolveSessionListReadParams({
    axes,
    options,
    labels,
    shelf,
    filterParams,
    groupFilters,
  });
  // Strip and Drawer take whole instance threads out of every row and facets read (Key Decisions).
  const placementParams = sessionListPlacementParams(
    preferences.alwaysOn,
    sessionListPlacementSuspended({
      filters: listFilters,
      search: remoteSearch,
      labelView: labels.labelState.view,
      shelf,
    })
  );
  const placedGroupFilters = { ...read.effectiveGroupFilters, ...placementParams };
  const grouping = useSessionListGroups({
    groupBy,
    scope,
    lens: read.effectiveLens,
    workspaces,
    shelf,
    showAutomation,
    filterParams: { ...read.effectiveFilterParams, ...placementParams },
    search: remoteSearch,
    worktreeId: options.worktreeId,
    pinned: read.effectiveGroupFilters.pinned,
    enabled: read.listed,
    computerId,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
    multiProfileLabel: read.multiProfileLabel,
  });
  const pinned = useSessionListPinnedRead({
    scope,
    pair,
    groupFilters: read.effectivePinnedFilters,
    sort: preferences.sort,
    enabled: read.pinnedEnabled,
    shelf,
    pending: read.pending,
    computerId,
    lens: read.effectiveLens,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
    allowReorder: !options.multiComputer && !readOnly,
    multiProfileLabel: read.multiProfileLabel,
  });
  const arranged = useProjectFolderGroups({
    groups: grouping.groups,
    groupBy,
    breadth,
    lens,
    workspaces,
    showEmptyProjects: sidebar.showEmptyProjects,
    enabled: enabled && !readOnly,
    computerId,
  });
  const folders = useSessionFolders(
    sessionFoldersInput({ pair, remote, enabled, flat, readOnly, computerId }, profile.destination)
  );
  const { catalog, partitions } = useSessionListContainerCatalog(
    {
      scope,
      pair,
      lens: read.effectiveLens,
      computerId: read.remoteComputerId,
      matchedWorkspaceIds: options.matchedWorkspaceIds,
    },
    {
      groupFilters: placedGroupFilters,
      sort: preferences.sort,
      shelf,
      labelView: labels.labelState.view,
      labelSources: labels.labelSources,
    },
    folders,
    read.listed && (flat || read.hasLabelGrouping),
    search
  );
  // The footer counts the whole scope, always-on threads included, so it reads without
  // `placementParams`: under Strip/Drawer that is one more facets request than the groups make.
  const totals = useSessionListTotals({
    scope,
    lens: read.effectiveLens,
    search: remoteSearch,
    worktreeId: options.worktreeId,
    shelf,
    showAutomation,
    filterParams: read.effectiveFilterParams,
    enabled: enabled && read.labelReadEnabled,
    computerId,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
    multiProfileLabel: read.multiProfileLabel,
  });
  const needsYou = useSessionListNeedsYouRead({
    scope,
    groupFilters: read.effectivePinnedFilters,
    enabled: read.pinnedEnabled && !read.multiProfileLabel.enabled,
    hasAttention: (totals?.needsYou ?? 0) > 0,
    shelf,
    sort: preferences.sort,
    pending: read.pending,
    computerId,
    lens: read.effectiveLens,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
  });
  const laterCount = useSessionListLaterCount({
    scope,
    lens,
    worktreeId: options.worktreeId,
    enabled,
    computerId,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
  });
  const archivedCount = useSessionListArchivedCount({
    scope,
    lens,
    enabled: enabled && shelf === "archive",
    computerId,
    matchedWorkspaceIds: options.matchedWorkspaceIds,
  });
  const awaiting = awaitingReads<NonNullable<SessionListViewModel["catalog"]>>(
    flat || read.hasLabelGrouping
      ? settledSearchCatalog(catalog, search === remoteSearch)
      : undefined,
    grouping.loading,
    read.pending
  );
  const groupFolds = useSessionGroupFolds(scope, groupBy, read.remoteComputerId);

  const [topTab, setTopTab] = useState<SessionListTopTab>("needs_you");
  return {
    topTab,
    setTopTab,
    ...buildSessionListViewModel(
      {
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
        groupFilters: placedGroupFilters,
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
      },
      locale
    ),
  };
}
