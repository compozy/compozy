import { type Locale } from "@compozy/i18n";
import type { UseQueryResult } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { MultiProfileCursorEntry } from "../hooks/use-multi-profile-cursor-pages";
import { isLabeledCatalogDeniedError } from "./session-labeled-catalog-gate";
import { scopedCatalogFilters } from "./session-catalog-helpers";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type {
  MultiProfileLabelCatalogResult,
  MultiProfileLabelSourceFailure,
  MultiProfileLabelSourceIssue,
} from "../hooks/use-session-list-multi-profile-labels";
import { sessionCatalogPagesRows } from "./session-catalog-ancestors";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compileLabelReadForSource,
  projectSortOrderForSource,
} from "./session-labels-query-model";
import { stripLabelQueryParams } from "./session-labels-target-query";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import {
  compareThreadUnits,
  groupRowsIntoThreads,
  mergeSessionFacetsResponses,
  type SessionFacetsData,
  type ThreadUnit,
} from "./session-list-multi-profile-merge";
import { sessionListSortParam, type SessionListSort } from "./session-list-preferences";
import type { SessionListShelf } from "./session-list-shelf";
import type { SessionListFilters } from "../types";

export interface MultiProfileCatalogSpec {
  sk: string;
  src: SessionLabelSourceCatalog;
  sourceIndex: number;
  filters: SessionListFilters;
}

export function buildMultiProfileCatalogSpecs(input: {
  catalogs: readonly SessionLabelSourceCatalog[];
  normalizedComputer: ComputerId;
  scope: DataScope | null;
  matchedWorkspaceIds?: readonly string[] | null;
  baseFilters: SessionListFilters;
  sort: SessionListSort;
  shelf: SessionListShelf;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  effectiveFacets: readonly SharedLabelFacet[];
  computerSortFacet: SharedLabelFacet | undefined;
  useCommonSortOrder: boolean;
  bucketIdBySource?: ReadonlyMap<string, string | null>;
  skipTotal: boolean;
}): MultiProfileCatalogSpec[] {
  const {
    catalogs,
    normalizedComputer,
    scope,
    matchedWorkspaceIds,
    baseFilters,
    sort,
    shelf,
    labelView,
    labelSources,
    effectiveFacets,
    computerSortFacet,
    useCommonSortOrder,
    bucketIdBySource,
    skipTotal,
  } = input;
  const stripped = stripLabelQueryParams(baseFilters);
  const fallbackSort = sessionListSortParam(sort, {
    singlePair: false,
    shelved: shelf !== "active",
  });

  return catalogs.flatMap((src, sourceIndex) => {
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
}

/**
 * The `instance_threads` mode every answered profile applied (#2471): Strip and Drawer render
 * only when each profile's daemon read the rows without the agents' threads. A profile that
 * predates the parameter, or that disagrees, leaves it unset, so the list renders Inline.
 */
export function unanimousInstanceThreads(
  entries: readonly Pick<MultiProfileCursorEntry<MultiProfileCatalogSpec>, "status" | "pages">[]
): "include" | "exclude" | "only" | undefined {
  const modes = new Set(
    entries.flatMap(entry => (entry.status === "ok" ? [entry.pages[0]?.instance_threads] : []))
  );
  if (modes.size !== 1) return undefined;
  return [...modes][0] ?? undefined;
}

export function aggregateMultiProfileCatalogResult(
  input: {
    specs: readonly MultiProfileCatalogSpec[];
    paged: {
      entries: readonly MultiProfileCursorEntry<MultiProfileCatalogSpec>[];
      loading: boolean;
      loadingMore: boolean;
      retryableFailed: boolean;
      loadMoreFailed: boolean;
      pushCursor: (sourceKey: string, nextCursor: string) => void;
      retrySource: (sourceKey: string) => void;
      retryFailed: () => void;
    };
    normalizedComputer: ComputerId;
    computerSortFacet: SharedLabelFacet | undefined;
    labelView: SessionLabelViewState | undefined;
    sort: SessionListSort;
    enabled: boolean;
  },
  locale: Locale
): MultiProfileLabelCatalogResult {
  const { specs, paged, normalizedComputer, computerSortFacet, labelView, sort, enabled } = input;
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
      if (tail && (!blockingCutoff || compareThreadUnits(tail, blockingCutoff, sort, locale) < 0)) {
        blockingCutoff = tail;
        blockingSourceKey = entry.spec.sk;
      } else if (!blockingSourceKey) {
        blockingSourceKey = entry.spec.sk;
      }
    }
  }

  allUnits.sort((a, b) => compareThreadUnits(a, b, sort, locale));
  const visibleUnits = blockingCutoff
    ? allUnits.filter(unit => compareThreadUnits(unit, blockingCutoff!, sort, locale) <= 0)
    : allUnits;
  const visibleSessions = visibleUnits.flatMap(unit => unit.rows);
  const hasMore = nextCursorBySource.size > 0;

  const healthyTotal =
    enabled && (healthyTotalCount > 0 || (specs.length === 0 && unavailableSpecKeys.size === 0))
      ? totalSum
      : undefined;

  const instanceThreads = enabled ? unanimousInstanceThreads(paged.entries) : undefined;
  return {
    sessions: enabled ? visibleSessions : [],
    ...(instanceThreads ? { instanceThreads } : {}),
    total: enabled && allHaveTotal ? totalSum : undefined,
    healthyTotal,
    partialTotal: unavailableSpecKeys.size > 0,
    failedProfiles: enabled ? failedProfiles : [],
    deniedProfiles: enabled ? deniedProfiles : [],
    unavailableSpecKeys,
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

export function buildMultiProfileFacetSpecs(input: {
  okCatalogs: readonly SessionLabelSourceCatalog[];
  normalizedComputer: ComputerId;
  baseFilters: SessionListFilters;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
}) {
  const { okCatalogs, normalizedComputer, baseFilters, labelView, labelSources } = input;
  const {
    all_profiles: _dropAllProfiles,
    profile: _dropProfile,
    ...baseNoProfile
  } = stripLabelQueryParams(baseFilters);
  return okCatalogs.flatMap(src => {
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
}

export function aggregateMultiProfileFacets(input: {
  enabled: boolean;
  queries: readonly UseQueryResult<SessionFacetsData>[];
  specsCount: number;
  okCatalogsCount: number;
  hasLoadingCatalog: boolean;
}): {
  data: SessionFacetsData | undefined;
  isLoading: boolean;
  isError: boolean;
  refetch: () => void;
} {
  const { enabled, queries, specsCount, okCatalogsCount, hasLoadingCatalog } = input;
  if (!enabled) {
    return { data: undefined, isLoading: false, isError: false, refetch: () => undefined };
  }
  const healthyResponses: SessionFacetsData[] = [];
  let isLoading = false;
  let retryableFailed = false;
  for (const q of queries) {
    if (q.isLoading) isLoading = true;
    if (q.isError) {
      if (!isLabeledCatalogDeniedError(q.error)) retryableFailed = true;
      continue;
    }
    if (q.data) healthyResponses.push(q.data);
  }

  const settledZero = specsCount === 0 && okCatalogsCount > 0 && !hasLoadingCatalog;
  const merged =
    healthyResponses.length > 0 || settledZero
      ? mergeSessionFacetsResponses(healthyResponses)
      : undefined;
  const zeroHealthyWithFailure =
    retryableFailed && (healthyResponses.length === 0 || (merged?.facets.all ?? 0) === 0);

  return {
    data: merged,
    isLoading:
      (isLoading || (specsCount === 0 && hasLoadingCatalog)) && healthyResponses.length === 0,
    isError: zeroHealthyWithFailure,
    refetch: () => {
      const retryable = queries.filter(q => q.isError && !isLabeledCatalogDeniedError(q.error));
      const targets =
        retryable.length > 0
          ? retryable
          : queries.filter(q => !(q.isError && isLabeledCatalogDeniedError(q.error)));
      for (const q of targets) {
        void q.refetch();
      }
    },
  };
}
