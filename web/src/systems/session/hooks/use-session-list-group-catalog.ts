import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { sessionListGroupFilters, type SessionListGroupSpec } from "../lib/session-list-groups";

import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import { translateLabelFiltersForTarget } from "../lib/session-labels-query-model";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { sessionListPartitionFolders } from "../lib/session-list-partitions";
import { SESSION_LIST_MIN_THREADS } from "../lib/session-list-view-helpers";
import { folderComputerFoldKey, type SessionFoldSet } from "../lib/session-sidebar-scope";
import type { SessionFoldersState } from "./use-session-folders";
import { useMultiProfileLabelCatalog } from "./use-session-list-multi-profile-labels";
import { useSessionListPartitions } from "./use-session-list-partitions";
import { useSessionSidebarState } from "./use-session-sidebar-state";

import { useSessionCatalog } from "./use-session-catalog";
import type { SessionListViewModel } from "./use-session-list-view";
import { useSessionListContextThreads } from "./use-subagent-context-sessions";

type GroupCatalog = ReturnType<typeof useSessionCatalog>;
type CatalogScope = Omit<
  Pick<SessionListGroupSpec, "scope" | "lens" | "pair" | "computerId">,
  "scope"
> & {
  scope: SessionListGroupSpec["scope"] | null;
  matchedWorkspaceIds?: readonly string[] | null;
};
type CatalogView = Pick<
  SessionListViewModel,
  "groupFilters" | "sort" | "shelf" | "labelView" | "labelSources"
>;

/**
 * A pair group's own page. A pair with no sessions in view skips the read but keeps its
 * folders, so a folder created from its + shows at once (#1085). A disabled read still
 * holds its last page or error, so the group reads as settled and empty instead.
 */
export function useSessionListGroupCatalog(
  group: CatalogScope & Pick<SessionListGroupSpec, "total">,
  view: CatalogView,
  folders: SessionFoldersState,
  search: string
) {
  const listed = group.total > 0;
  const result = useSessionListContainerCatalog(group, view, folders, listed, search);
  return listed ? result : { catalog: settledEmptyCatalog(result.catalog), partitions: undefined };
}

/** A pair group's page and its threads, its subagents placed in their thread's context. */
export function useSessionListGroupThreads(
  group: CatalogScope & Pick<SessionListGroupSpec, "total">,
  view: CatalogView & Pick<SessionListViewModel, "search" | "filtering">,
  folders: SessionFoldersState
) {
  const search = view.search ?? "";
  const { catalog, partitions } = useSessionListGroupCatalog(group, view, folders, search);
  const { threads } = useSessionListContextThreads(catalog.sessions, {
    search,
    shelf: view.shelf,
    filtering: view.filtering,
  });
  return { catalog, partitions, threads };
}

function resolveContainerCatalogPlan(input: {
  group: CatalogScope;
  view: CatalogView;
  folders: SessionFoldersState;
  enabled: boolean;
  search: string;
  folderFolds: SessionFoldSet;
}) {
  const { group, view, folders, enabled, search, folderFolds } = input;
  const computerId: ComputerId = group.computerId ?? group.pair?.computerId ?? LOCAL_COMPUTER_ID;
  const remote = isRemoteComputerId(computerId);
  const scopedFolds: SessionFoldSet = remote
    ? { has: id => folderFolds.has(folderComputerFoldKey(computerId, id)) }
    : folderFolds;
  const isLabelGrouped = view.labelView?.groupBy != null;
  const rawFilters = sessionListGroupFilters(
    view,
    group,
    !isLabelGrouped && folders.layout !== undefined
  );
  const computerCatalogs =
    view.labelSources?.sources.filter(item => item.computerId === computerId) ?? [];
  const concreteProfile =
    group.pair?.profile ??
    ("profile" in group.lens && group.lens.profile
      ? group.lens.profile
      : computerCatalogs.length === 1
        ? computerCatalogs[0]!.profileId
        : undefined);
  const hasLabelConstraints =
    view.labelView !== undefined &&
    (hasActiveLabelFilters(view.labelView) ||
      view.labelView.sortGroup !== null ||
      view.labelView.groupBy !== null);
  const useMultiProfile =
    enabled &&
    concreteProfile === undefined &&
    hasLabelConstraints &&
    computerCatalogs.length > 1 &&
    view.labelView?.groupBy === null;
  const translated = translateLabelFiltersForTarget({
    baseFilters: rawFilters,
    computerId,
    profileId: concreteProfile,
    labelView: view.labelView,
    labelSources: view.labelSources,
    mode: "list",
    includeGroupBy: true,
  });
  const effectiveLens =
    concreteProfile && translated.filters.label_catalog_revision
      ? { profile: concreteProfile }
      : group.lens;
  const filters = translated.filters;
  const labelBucketHeadOnly = Boolean(
    (filters.label_group_by && !filters.label_bucket) ||
    (view.labelView?.groupBy && translated.missingGroupingAxis)
  );
  const catalogFilters = labelBucketHeadOnly
    ? {
        ...filters,
        limit: 1,
        ...(translated.missingGroupingAxis ? { skip_total: false } : {}),
      }
    : filters;
  const effectiveEnabled = enabled && !useMultiProfile && translated.enabled;
  const searchUnsettled = search.trim() !== (filters.q ?? "").trim();
  return {
    computerId,
    scopedFolds,
    rawFilters,
    useMultiProfile,
    translated,
    effectiveLens,
    filters,
    labelBucketHeadOnly,
    catalogFilters,
    effectiveEnabled,
    searchUnsettled,
  };
}

export function useSessionListContainerCatalog(
  group: CatalogScope,
  view: CatalogView,
  folders: SessionFoldersState,
  enabled: boolean,
  search: string
) {
  const { folderFolds } = useSessionSidebarState();
  const plan = resolveContainerCatalogPlan({ group, view, folders, enabled, search, folderFolds });
  const partitions = useSessionListPartitions(
    sessionCatalogScopedFilters(group.scope, plan.filters, plan.effectiveLens),
    plan.labelBucketHeadOnly
      ? undefined
      : sessionListPartitionFolders(folders.layout?.folders, folders.pendingEdits),
    plan.scopedFolds,
    plan.effectiveEnabled && !plan.labelBucketHeadOnly,
    plan.searchUnsettled,
    folders.pendingEdits,
    plan.computerId,
    SESSION_LIST_MIN_THREADS
  );
  const read = useSessionCatalog(
    group.scope,
    plan.catalogFilters,
    plan.effectiveEnabled && !partitions && (plan.labelBucketHeadOnly || !folders.loading),
    {
      facets: false,
      lens: plan.effectiveLens,
      computerId: plan.computerId,
      matchedWorkspaceIds: group.matchedWorkspaceIds,
      minThreads:
        plan.searchUnsettled || plan.labelBucketHeadOnly ? undefined : SESSION_LIST_MIN_THREADS,
      labelHead: plan.labelBucketHeadOnly,
    }
  );
  const multiProfileCatalog = useMultiProfileLabelCatalog({
    scope: group.scope,
    computerId: plan.computerId,
    matchedWorkspaceIds: group.matchedWorkspaceIds,
    baseFilters: plan.rawFilters,
    sort: view.sort,
    shelf: view.shelf,
    labelView: view.labelView,
    labelSources: view.labelSources,
    enabled: plan.useMultiProfile,
  });
  if (plan.useMultiProfile) {
    return { catalog: multiProfileCatalog, partitions: undefined };
  }
  if (plan.translated.impossible || plan.translated.blockedByCatalog) {
    return { catalog: settledEmptyCatalog(read), partitions: undefined };
  }
  const catalog = partitions?.catalog ?? {
    ...read,
    loading: read.loading || (!plan.labelBucketHeadOnly && folders.loading === true),
  };
  return { catalog, partitions };
}

/** A group catalog with nothing in view: no rows, nothing loading, failed, or paging. */
function settledEmptyCatalog(catalog: GroupCatalog): GroupCatalog {
  return {
    ...catalog,
    sessions: [],
    loading: false,
    placeholder: false,
    loadingMore: false,
    failed: false,
    loadMoreFailed: false,
    hasMore: false,
    paging: false,
  };
}
