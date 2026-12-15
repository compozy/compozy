import { useQueries } from "@tanstack/react-query";
import { useState } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import {
  sessionCatalogPageQueryOptions,
  sessionFacetsOptions,
} from "../lib/session-catalog-options";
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
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { scopedCatalogFilters, type useSessionCatalog } from "./use-session-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionListPinnedRead } from "./use-session-list-pinned-read";

export { computerProfileCatalogs };

export interface MultiProfileLabelOption {
  enabled: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
}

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
}: MultiProfileLabelCatalogInput): ReturnType<typeof useSessionCatalog> {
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
  const [cursorState, setCursorState] = useState<{
    sig: string;
    bySource: Record<string, string[]>;
  }>({ sig: signature, bySource: {} });
  const activeCursors = cursorState.sig === signature ? cursorState.bySource : {};

  const slotDefs = specs.flatMap(spec => {
    const extraCursors = activeCursors[spec.sk] ?? [];
    return [
      { spec, cursor: undefined as string | undefined },
      ...extraCursors.map(cursor => ({ spec, cursor })),
    ];
  });

  const queries = useQueries({
    queries: slotDefs.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.spec.filters, slot.cursor, normalizedComputer),
      enabled: enabled && scope !== null,
    })),
  });

  const queryBySource = new Map<string, (typeof queries)[number][]>();
  slotDefs.forEach((slot, index) => {
    const list = queryBySource.get(slot.spec.sk) ?? [];
    list.push(queries[index]!);
    queryBySource.set(slot.spec.sk, list);
  });

  const rankMap = buildCommonLabelRankMap(
    computerSortFacet,
    specs.map(spec => spec.sk)
  );

  const allUnits: ThreadUnit[] = [];
  const nextCursorBySource = new Map<string, string>();
  const failedSourceKeys = new Set<string>();
  let blockingCutoff: ThreadUnit | null = null;
  let blockingSourceKey: string | null = null;
  let totalSum = 0;
  let allHaveTotal = specs.length > 0;
  let loading = false;
  let failed = false;
  let loadMoreFailed = false;
  let loadingMore = false;

  for (const spec of specs) {
    const sourceQueries = queryBySource.get(spec.sk) ?? [];
    const firstQ = sourceQueries[0];
    const lastQ = sourceQueries.at(-1);
    const sourceErrored = sourceQueries.some(q => q.isError);
    if (firstQ?.isLoading) loading = true;
    if (firstQ?.isError) failed = true;
    if (sourceQueries.length > 1 && lastQ?.isError) {
      failed = true;
      loadMoreFailed = true;
    }
    if (sourceQueries.length > 1 && lastQ?.isFetching) loadingMore = true;

    // Never surface stale cached rows or stale continuation cursors from an errored source.
    if (sourceErrored) {
      failedSourceKeys.add(spec.sk);
      allHaveTotal = false;
      continue;
    }

    const pages: SessionCatalogPageResponse[] = [];
    for (const q of sourceQueries) {
      if (q.data) pages.push(q.data);
    }
    const firstTotal = pages[0]?.page.total;
    if (typeof firstTotal === "number") totalSum += firstTotal;
    else allHaveTotal = false;

    const rows = sessionCatalogPagesRows(pages);
    const units = groupRowsIntoThreads(rows, spec.sk, root =>
      labelView?.sortGroup
        ? commonLabelSortTuple({
            sortKey: root.label_sort_key,
            session: root,
            computerId: normalizedComputer,
            profileId: spec.src.profileId,
            rankMap,
            sourceIndex: spec.sourceIndex,
          })
        : null
    );
    allUnits.push(...units);

    const lastPage = pages.at(-1);
    if (lastPage?.page.has_more && lastPage.page.next_cursor) {
      nextCursorBySource.set(spec.sk, lastPage.page.next_cursor);
      const tail = units.at(-1);
      if (tail && (!blockingCutoff || compareThreadUnits(tail, blockingCutoff, sort) < 0)) {
        blockingCutoff = tail;
        blockingSourceKey = spec.sk;
      } else if (!blockingSourceKey) {
        blockingSourceKey = spec.sk;
      }
    }
  }

  allUnits.sort((a, b) => compareThreadUnits(a, b, sort));
  const visibleUnits = blockingCutoff
    ? allUnits.filter(unit => compareThreadUnits(unit, blockingCutoff!, sort) <= 0)
    : allUnits;
  const visibleSessions = visibleUnits.flatMap(unit => unit.rows);
  const hasMore = nextCursorBySource.size > 0;

  return {
    sessions: enabled ? visibleSessions : [],
    total: enabled && allHaveTotal ? totalSum : undefined,
    working: undefined,
    needsYou: undefined,
    facets: undefined,
    loading: enabled && loading && visibleSessions.length === 0,
    placeholder: false,
    loadingMore: enabled && loadingMore,
    failed: enabled && failed,
    loadMoreFailed: enabled && loadMoreFailed,
    hasMore: enabled && hasMore,
    paging: enabled && loadingMore,
    loadMore: () => {
      if (!enabled || loadingMore) return;
      const targetKey = blockingSourceKey ?? [...nextCursorBySource.keys()][0];
      if (!targetKey) return;
      const nextCursor = nextCursorBySource.get(targetKey);
      if (!nextCursor) return;
      setCursorState(prev => {
        const base = prev.sig === signature ? prev.bySource : {};
        const existing = base[targetKey] ?? [];
        if (existing.includes(nextCursor)) return prev;
        return {
          sig: signature,
          bySource: { ...base, [targetKey]: [...existing, nextCursor] },
        };
      });
    },
    retry: () => {
      // Rebuild failed profiles from page 1 without replaying saved cursors from the failed read.
      if (failedSourceKeys.size > 0) {
        setCursorState(prev => {
          const base = prev.sig === signature ? prev.bySource : {};
          const next: Record<string, string[]> = {};
          for (const [key, cursors] of Object.entries(base)) {
            if (!failedSourceKeys.has(key)) next[key] = cursors;
          }
          return { sig: signature, bySource: next };
        });
      }
      for (const spec of specs) {
        if (!failedSourceKeys.has(spec.sk)) continue;
        const firstQ = queryBySource.get(spec.sk)?.[0];
        if (firstQ) void firstQ.refetch();
      }
    },
  };
}

/**
 * Per-profile Pinned read for one computer with multiple profiles under label constraints:
 * never sends `all_profiles=true`, and preserves healthy siblings when one profile fails.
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
    return [{ sk: sourceCatalogKey(normalizedComputer, src.profileId), filters: scoped }];
  });

  const queries = useQueries({
    queries: specs.map(spec => ({
      ...sessionCatalogPageQueryOptions(spec.filters, undefined, normalizedComputer),
      enabled: enabled && scope !== null,
    })),
  });

  const seen = new Set<string>();
  const sessions: SessionPayload[] = [];
  let loading = false;
  let failed = false;
  let more = false;
  for (const q of queries) {
    if (q.isLoading) loading = true;
    if (q.isError) {
      failed = true;
      continue;
    }
    if (q.data?.page.has_more) more = true;
    if (q.data) {
      for (const row of sessionCatalogPagesRows([q.data])) {
        const key = sessionRowKeyFor(row);
        if (!seen.has(key)) {
          seen.add(key);
          sessions.push(row);
        }
      }
    }
  }

  return {
    sessions: pending ? [] : sessions,
    loading: (loading && sessions.length === 0) || pending,
    failed,
    more,
    retry: () => {
      for (const q of queries) {
        if (q.isError) void q.refetch();
      }
    },
  };
}

/**
 * Per-profile facets aggregation for one computer with multiple profiles under label constraints:
 * issues one concrete `{ profile }` facets read per eligible profile without `all_profiles=true`.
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
  let isError = false;
  for (const q of queries) {
    if (q.isLoading) isLoading = true;
    if (q.isError) {
      isError = true;
      continue;
    }
    if (q.data) healthyResponses.push(q.data);
  }

  const settledZero = specs.length === 0 && okCatalogs.length > 0 && !hasLoadingCatalog;
  const data =
    healthyResponses.length > 0 || settledZero
      ? mergeSessionFacetsResponses(healthyResponses)
      : undefined;

  return {
    data,
    isLoading:
      (isLoading || (specs.length === 0 && hasLoadingCatalog)) && healthyResponses.length === 0,
    isError: isError && healthyResponses.length === 0,
    refetch: () => {
      for (const q of queries) {
        void q.refetch();
      }
    },
  };
}
