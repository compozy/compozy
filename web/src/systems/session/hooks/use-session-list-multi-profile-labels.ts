import { useQueries } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compileLabelReadForSource,
  projectSortOrderForSource,
} from "../lib/session-labels-query-model";
import { stripLabelQueryParams } from "../lib/session-labels-target-query";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import {
  compareThreadUnits,
  computerProfileCatalogs,
  groupRowsIntoThreads,
  mergeSessionFacetsResponses,
  resolveMultiProfileSortContext,
  type SessionFacetsData,
  type ThreadUnit,
} from "../lib/session-list-multi-profile-merge";
import { sessionListPinnedFilters } from "../lib/session-list-pinned";
import { sessionListSortParam, type SessionListSort } from "../lib/session-list-preferences";
import type { SessionListShelf } from "../lib/session-list-shelf";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../types";
import {
  isDeniedLabelQueryError,
  useMultiProfileCursorPages,
} from "./use-multi-profile-cursor-pages";
import { scopedCatalogFilters, type useSessionCatalog } from "./use-session-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionListPinnedRead } from "./use-session-list-pinned-read";

export { computerProfileCatalogs };

export interface MultiProfileLabelOption {
  enabled: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
}

export interface MultiProfileLabelSourceIssue {
  /** Profile identifier on the target computer. */
  id: string;
  /** Exact `sourceCatalogKey(computerId, profileId)` key. */
  specKey: string;
  /** Display name of the profile. */
  name: string;
}

export interface MultiProfileLabelSourceFailure extends MultiProfileLabelSourceIssue {
  /** Rebuilds only this failed profile from page 1 without touching healthy siblings. */
  retry: () => void;
}

export type MultiProfileLabelCatalogResult = ReturnType<typeof useSessionCatalog> & {
  /** Exact sum of server `page.total` across healthy profiles that returned a numeric total. */
  healthyTotal: number | undefined;
  /** True when at least one profile is unavailable so `healthyTotal` is partial. */
  partialTotal: boolean;
  /** Retryable failed per-profile sources (excludes 403 denied profiles). */
  failedProfiles: readonly MultiProfileLabelSourceFailure[];
  /** Denied (403) per-profile sources (no retry). */
  deniedProfiles: readonly MultiProfileLabelSourceIssue[];
  /** Exact `sourceCatalogKey(computerId, profileId)` keys of every unavailable profile. */
  unavailableSpecKeys: ReadonlySet<string>;
};

export interface MultiProfileLabelCatalogInput {
  scope: DataScope | null;
  computerId: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  baseFilters: SessionListFilters;
  sort: SessionListSort;
  shelf: SessionListShelf;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
  /** Optional per-profile bucket override (used by `SessionListLabelSectionsBody`). */
  bucketIdBySource?: ReadonlyMap<string, string | null>;
  skipTotal?: boolean;
}

/**
 * Multi-profile label catalog read for one computer: compiles and pages one concrete `{ profile }`
 * query per eligible catalog without sending `all_profiles=true`, merges complete threads in that
 * computer's own order, and advances only the blocking profile cursor on `loadMore`.
 */
export function useMultiProfileLabelCatalog({
  scope,
  computerId,
  matchedWorkspaceIds,
  baseFilters,
  sort,
  shelf,
  labelView,
  labelSources,
  enabled,
  bucketIdBySource,
  skipTotal = true,
}: MultiProfileLabelCatalogInput): MultiProfileLabelCatalogResult {
  const normalizedComputer = normalizeComputerId(computerId);
  const catalogs = computerProfileCatalogs(labelSources, normalizedComputer);
  const { computerFacets, computerSortFacet, useCommonSortOrder } = resolveMultiProfileSortContext(
    catalogs,
    labelSources?.facets ?? [],
    normalizedComputer,
    labelView?.sortGroup
  );
  const effectiveFacets = computerFacets.length > 0 ? computerFacets : (labelSources?.facets ?? []);
  const stripped = stripLabelQueryParams(baseFilters);
  const fallbackSort = sessionListSortParam(sort, {
    singlePair: false,
    shelved: shelf !== "active",
  });

  const specs = catalogs.flatMap((src, sourceIndex) => {
    const sk = sourceCatalogKey(normalizedComputer, src.profileId);
    if (bucketIdBySource !== undefined && !bucketIdBySource.has(sk)) return [];
    const bucketOverride = bucketIdBySource?.get(sk);
    const viewForCompile: SessionLabelViewState | undefined = labelView
      ? {
          ...labelView,
          groupBy: bucketIdBySource !== undefined ? labelView.groupBy : null,
          columnGroup: null,
        }
      : undefined;
    if (!viewForCompile || src.status !== "ok") return [];

    const compiled = compileLabelReadForSource({
      view: viewForCompile,
      facets: labelSources?.facets ?? effectiveFacets,
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: false,
      ...(bucketIdBySource !== undefined ? { bucketId: bucketOverride } : {}),
    });
    if (compiled.impossible || compiled.blockedByCatalog) return [];

    const sortOrder =
      useCommonSortOrder && computerSortFacet && compiled.sourceSortGroupId
        ? projectSortOrderForSource(computerSortFacet, src, compiled.sourceSortGroupId)
        : [];
    const mergedParams = {
      ...compiled.params,
      ...(sortOrder.length > 0 ? { label_sort_order: sortOrder } : {}),
    };
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      scope,
      {
        ...stripped,
        ...mergedParams,
        sort: mergedParams.label_sort_group ? "label" : fallbackSort,
        ...(skipTotal ? {} : { skip_total: false }),
      },
      { profile: src.profileId },
      normalizedComputer,
      matchedWorkspaceIds
    );
    if (emptyRemoteMatch || scope === null) return [];
    return [{ sk, src, sourceIndex, filters: scoped }];
  });

  const signature = JSON.stringify(specs.map(spec => [spec.sk, spec.src.revision, spec.filters]));
  const paged = useMultiProfileCursorPages({
    specs,
    signature,
    computerId: normalizedComputer,
    enabled: enabled && scope !== null,
  });

  const rankMap = buildCommonLabelRankMap(
    computerSortFacet,
    specs.map(spec => spec.sk)
  );

  const allUnits: ThreadUnit[] = [];
  const nextCursorBySource = new Map<string, string>();
  const failedProfiles: MultiProfileLabelSourceFailure[] = [];
  const deniedProfiles: MultiProfileLabelSourceIssue[] = [];
  const unavailableSpecKeys = new Set<string>();
  let blockingCutoff: ThreadUnit | null = null;
  let blockingSourceKey: string | null = null;
  let totalSum = 0;
  let healthyTotalCount = 0;
  let allHaveTotal = specs.length > 0;

  for (const entry of paged.entries) {
    if (entry.status !== "ok") {
      allHaveTotal = false;
      unavailableSpecKeys.add(entry.spec.sk);
      const issue: MultiProfileLabelSourceIssue = {
        id: entry.spec.src.profileId,
        specKey: entry.spec.sk,
        name: entry.spec.src.profileName,
      };
      if (entry.denied) {
        deniedProfiles.push(issue);
      } else if (entry.retryable) {
        failedProfiles.push({
          ...issue,
          retry: () => paged.retrySource(entry.spec.sk),
        });
      }
      continue;
    }
    const firstTotal = entry.pages[0]?.page.total;
    if (typeof firstTotal === "number" && Number.isSafeInteger(firstTotal) && firstTotal >= 0) {
      totalSum += firstTotal;
      healthyTotalCount += 1;
    } else {
      allHaveTotal = false;
    }

    const rows = sessionCatalogPagesRows(entry.pages);
    const units = groupRowsIntoThreads(rows, entry.spec.sk, root =>
      labelView?.sortGroup
        ? commonLabelSortTuple({
            sortKey: root.label_sort_key,
            session: root,
            computerId: normalizedComputer,
            profileId: entry.spec.src.profileId,
            rankMap,
            sourceIndex: entry.spec.sourceIndex,
          })
        : null
    );
    allUnits.push(...units);

    if (entry.nextCursor) {
      nextCursorBySource.set(entry.spec.sk, entry.nextCursor);
      const tail = units.at(-1);
      if (tail && (!blockingCutoff || compareThreadUnits(tail, blockingCutoff, sort) < 0)) {
        blockingCutoff = tail;
        blockingSourceKey = entry.spec.sk;
      } else if (!blockingSourceKey) {
        blockingSourceKey = entry.spec.sk;
      }
    }
  }

  allUnits.sort((a, b) => compareThreadUnits(a, b, sort));
  const visibleUnits = blockingCutoff
    ? allUnits.filter(unit => compareThreadUnits(unit, blockingCutoff!, sort) <= 0)
    : allUnits;
  const visibleSessions = visibleUnits.flatMap(unit => unit.rows);
  const hasMore = nextCursorBySource.size > 0;

  const healthyTotal =
    enabled && (healthyTotalCount > 0 || (specs.length === 0 && unavailableSpecKeys.size === 0))
      ? totalSum
      : undefined;

  return {
    sessions: enabled ? visibleSessions : [],
    total: enabled && allHaveTotal ? totalSum : undefined,
    healthyTotal,
    partialTotal: enabled && unavailableSpecKeys.size > 0,
    failedProfiles: enabled ? failedProfiles : [],
    deniedProfiles: enabled ? deniedProfiles : [],
    unavailableSpecKeys: enabled ? unavailableSpecKeys : new Set<string>(),
    working: undefined,
    needsYou: undefined,
    facets: undefined,
    loading: enabled && paged.loading && visibleSessions.length === 0,
    placeholder: false,
    loadingMore: enabled && paged.loadingMore,
    failed: enabled && paged.retryableFailed,
    loadMoreFailed: enabled && paged.loadMoreFailed,
    hasMore: enabled && hasMore,
    paging: enabled && paged.loadingMore,
    loadMore: () => {
      if (!enabled || paged.loadingMore) return;
      const targetKey = blockingSourceKey ?? [...nextCursorBySource.keys()][0];
      if (!targetKey) return;
      const nextCursor = nextCursorBySource.get(targetKey);
      if (nextCursor) paged.pushCursor(targetKey, nextCursor);
    },
    retry: paged.retryFailed,
  };
}

/**
 * Per-profile Pinned read for one computer with multiple profiles under label constraints:
 * never sends `all_profiles=true`, pages per-profile cursors with full navigation (`catalog`),
 * preserves subtrees under pins, and keeps healthy siblings visible on partial failure.
 */
export function useMultiProfileLabelPinned({
  scope,
  computerId,
  matchedWorkspaceIds,
  groupFilters,
  labelView,
  labelSources,
  enabled,
  pending,
}: {
  scope: DataScope | null;
  computerId: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  groupFilters: SessionListFilters;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
  pending: boolean;
}): SessionListPinnedRead {
  const normalizedComputer = normalizeComputerId(computerId);
  const catalogs = computerProfileCatalogs(labelSources, normalizedComputer);
  const strippedPinned = sessionListPinnedFilters(stripLabelQueryParams(groupFilters));

  const specs = catalogs.flatMap(src => {
    if (!labelView || src.status !== "ok") return [];
    const compiled = compileLabelReadForSource({
      view: { ...labelView, sortGroup: null, groupBy: null, columnGroup: null },
      facets: labelSources?.facets ?? [],
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: true,
    });
    if (compiled.impossible || compiled.blockedByCatalog) return [];
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      scope,
      { ...strippedPinned, ...compiled.params },
      { profile: src.profileId },
      normalizedComputer,
      matchedWorkspaceIds
    );
    if (emptyRemoteMatch || scope === null) return [];
    return [
      {
        sk: sourceCatalogKey(normalizedComputer, src.profileId),
        revision: src.revision,
        filters: scoped,
      },
    ];
  });

  const signature = JSON.stringify(specs.map(spec => [spec.sk, spec.revision, spec.filters]));
  const paged = useMultiProfileCursorPages({
    specs,
    signature,
    computerId: normalizedComputer,
    enabled: enabled && scope !== null,
  });

  const seen = new Set<string>();
  const sessions: SessionPayload[] = [];
  let nextSource: { sk: string; cursor: string } | null = null;
  for (const entry of paged.entries) {
    if (entry.status !== "ok") continue;
    if (!nextSource && entry.nextCursor) {
      nextSource = { sk: entry.spec.sk, cursor: entry.nextCursor };
    }
    for (const row of sessionCatalogPagesRows(entry.pages)) {
      const key = sessionRowKeyFor(row);
      if (!seen.has(key)) {
        seen.add(key);
        sessions.push(row);
      }
    }
  }

  const visibleSessions = pending ? [] : sessions;
  const more = nextSource !== null;
  const loadMore = () => {
    if (!enabled || paged.loadingMore || !nextSource) return;
    paged.pushCursor(nextSource.sk, nextSource.cursor);
  };

  return {
    sessions: visibleSessions,
    loading: (paged.loading && sessions.length === 0) || pending,
    failed: paged.retryableFailed,
    more,
    retry: paged.retryFailed,
    catalog: {
      sessions: visibleSessions,
      paging: paged.loadingMore,
      hasMore: more,
      failed: paged.retryableFailed,
      loadMore,
      retry: paged.retryFailed,
    },
  };
}

/**
 * Per-profile facets aggregation for one computer with multiple profiles under label constraints:
 * issues one concrete `{ profile }` facets read per eligible profile without `all_profiles=true`.
 * Excludes denied (403) sources from Retry and surfaces recovery when healthy siblings return 0
 * alongside a retryable profile failure.
 */
export function useMultiProfileLabelFacets({
  baseFilters,
  computerId,
  labelView,
  labelSources,
  enabled,
}: {
  baseFilters: SessionListFilters;
  computerId: ComputerId;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
}): {
  data: SessionFacetsData | undefined;
  isLoading: boolean;
  isError: boolean;
  refetch: () => void;
} {
  const normalizedComputer = normalizeComputerId(computerId);
  const catalogs = computerProfileCatalogs(labelSources, normalizedComputer);
  const {
    all_profiles: _dropAllProfiles,
    profile: _dropProfile,
    ...baseNoProfile
  } = stripLabelQueryParams(baseFilters);
  const hasLoadingCatalog = catalogs.some(src => src.status === "loading");
  const okCatalogs = catalogs.filter(src => src.status === "ok");

  const specs = okCatalogs.flatMap(src => {
    if (!labelView) return [];
    const compiled = compileLabelReadForSource({
      view: { ...labelView, sortGroup: null, groupBy: null, columnGroup: null },
      facets: labelSources?.facets ?? [],
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: false,
    });
    if (compiled.impossible || compiled.blockedByCatalog) return [];
    return [
      {
        sk: sourceCatalogKey(normalizedComputer, src.profileId),
        filters: { ...baseNoProfile, ...compiled.params, profile: src.profileId },
      },
    ];
  });

  const queries = useQueries({
    queries: specs.map(spec => ({
      ...sessionFacetsOptions(spec.filters, normalizedComputer),
      enabled,
    })),
  });

  if (!enabled) {
    return { data: undefined, isLoading: false, isError: false, refetch: () => undefined };
  }

  const healthyResponses: SessionFacetsData[] = [];
  let isLoading = false;
  let retryableFailed = false;
  for (const q of queries) {
    if (q.isLoading) isLoading = true;
    if (q.isError) {
      if (!isDeniedLabelQueryError(q.error)) retryableFailed = true;
      continue;
    }
    if (q.data) healthyResponses.push(q.data);
  }

  const settledZero = specs.length === 0 && okCatalogs.length > 0 && !hasLoadingCatalog;
  const merged =
    healthyResponses.length > 0 || settledZero
      ? mergeSessionFacetsResponses(healthyResponses)
      : undefined;
  const zeroHealthyWithFailure =
    retryableFailed && (healthyResponses.length === 0 || (merged?.facets.all ?? 0) === 0);

  return {
    data: merged,
    isLoading:
      (isLoading || (specs.length === 0 && hasLoadingCatalog)) && healthyResponses.length === 0,
    isError: zeroHealthyWithFailure,
    refetch: () => {
      const retryable = queries.filter(q => q.isError && !isDeniedLabelQueryError(q.error));
      const targets =
        retryable.length > 0
          ? retryable
          : queries.filter(q => !(q.isError && isDeniedLabelQueryError(q.error)));
      for (const q of targets) {
        void q.refetch();
      }
    },
  };
}
