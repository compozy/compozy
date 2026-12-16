import { hashKey, QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useEffect, useEffectEvent, useState } from "react";

import { normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { findFacetByGroupRef, sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
} from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { sessionListSortParam } from "../lib/session-list-preferences";
import { readCachedOfflineThreadsForComputer } from "../lib/session-offline-catalog";
import {
  buildTogetherComputerFilters,
  buildTogetherPageSlots,
  mergeTogetherFlatRows,
  mergeTogetherThreadUnits,
  type TogetherFlatPageEntry,
} from "../lib/session-list-together";
import {
  buildTogetherContinuationSignature,
  buildTogetherFlatAvailability,
  isFailedTogetherLabelSlot,
  isValidTogetherLabelPage,
  mergeTogetherLabelThreads,
  reconcileTogetherLabelFailures,
  type TogetherLabelSpecFailure,
} from "../lib/session-list-together-labels";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import type { SessionListViewModel } from "./session-list-view-types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";

export interface TogetherLabelBucketTarget {
  key: string;
  isMissing: boolean;
  labelIdBySource: ReadonlyMap<string, string | null>;
}

interface TogetherSourceSpec {
  specKey: string;
  profileId?: string;
  source: ComputerSessionsSource;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  labelCatalog?: SessionLabelSourceCatalog;
}

interface TogetherPageSlot extends TogetherSourceSpec {
  sourceIndex: number;
  cursor: string | undefined;
}

interface TogetherPageResult {
  data?: SessionCatalogPageResponse;
  isLoading: boolean;
  isError: boolean;
  error?: unknown;
  refetch: () => Promise<{ data?: SessionCatalogPageResponse; isError: boolean }>;
}

function togetherFlatPages(
  querySpecs: readonly TogetherSourceSpec[],
  slots: readonly TogetherPageSlot[],
  queries: readonly TogetherPageResult[],
  queryClient: QueryClient | undefined,
  scope: DataScope | null,
  enabled: boolean,
  failedSpecs: Readonly<Record<string, TogetherLabelSpecFailure>>
) {
  if (!enabled) {
    return { entries: [] as TogetherFlatPageEntry[], loadingMore: false, initialLoading: false };
  }
  const buckets = querySpecs.map(spec => ({
    specKey: spec.specKey,
    profileId: spec.profileId,
    source: spec.source,
    sessions: [] as SessionPayload[],
    ancestors: new Map<string, SessionPayload>(),
    seen: new Set<string>(),
    hasMore: false,
    nextCursor: null as string | null,
    filters: spec.filters,
    skip: spec.emptyRemoteMatch,
    labelCatalog: spec.labelCatalog,
  }));
  let loadingMore = false;
  let initialLoading = false;

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const bucket = buckets[slot.sourceIndex]!;
    const query = queries[index];
    if (
      slot.emptyRemoteMatch ||
      slot.source.read !== "ok" ||
      scope === null ||
      slot.specKey in failedSpecs
    ) {
      continue;
    }
    if (query?.isLoading) {
      if (slot.cursor) loadingMore = true;
      else initialLoading = true;
    }
    if (query?.isError) continue;
    const page = query?.data;
    if (!page || !isValidTogetherLabelPage(slot.filters, page)) continue;
    for (const session of page.sessions) {
      if (bucket.seen.has(session.id)) continue;
      bucket.seen.add(session.id);
      bucket.sessions.push(session);
    }
    for (const ancestor of page.ancestors ?? []) {
      bucket.ancestors.set(ancestor.id, ancestor);
    }
    bucket.hasMore = Boolean(page.page.has_more && page.page.next_cursor);
    bucket.nextCursor = page.page.next_cursor || null;
  }

  const entries: TogetherFlatPageEntry[] = [];
  for (const bucket of buckets) {
    if (bucket.specKey in failedSpecs) continue;
    const identity = {
      sourceKey: bucket.specKey,
      ...(bucket.profileId !== undefined ? { profileId: bucket.profileId } : {}),
    };
    if (bucket.source.read === "offline" && !bucket.skip && scope !== null) {
      // Cached ancestors hold a search match in its thread: no detail read reaches the computer.
      const offline = readCachedOfflineThreadsForComputer(
        queryClient,
        bucket.source.key,
        bucket.filters
      );
      entries.push({
        ...identity,
        source: bucket.source,
        ...offline,
        hasMore: false,
        nextCursor: null,
      });
      continue;
    }
    entries.push({
      ...identity,
      source: bucket.source,
      sessions: bucket.sessions,
      ...(bucket.filters.include_ancestors && { ancestors: [...bucket.ancestors.values()] }),
      hasMore: bucket.hasMore,
      nextCursor: bucket.nextCursor,
    });
  }

  return { entries, loadingMore, initialLoading };
}

/** Reads and advances each computer's catalog independently in the Together list. */
export function useSessionListTogetherFlatPages({
  sources,
  scope,
  view,
  labelBucket,
  enabled = true,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: Pick<
    SessionListViewModel,
    "sort" | "shelf" | "groupFilters" | "labelView" | "labelSources"
  >;
  labelBucket?: TogetherLabelBucketTarget;
  enabled?: boolean;
}) {
  const queryClient = useContext(QueryClientContext);
  const profile = useProfileReadScope();
  const sortParam = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const labelView = view.labelView;
  const labelSources = view.labelSources;
  const hasLabelConstraints =
    labelView !== undefined &&
    labelSources !== undefined &&
    (hasActiveLabelFilters(labelView) ||
      labelView.sortGroup !== null ||
      labelView.groupBy !== null ||
      labelBucket !== undefined);
  const baseFilters: SessionListFilters = {
    ...(hasLabelConstraints ? stripLabelQueryParams(view.groupFilters) : view.groupFilters),
    sort: sortParam,
  };

  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );
  const querySpecs: TogetherSourceSpec[] = hasLabelConstraints
    ? answeredSources.flatMap(source => {
        const sourceId = normalizeComputerId(source.key);
        const catalogs = labelSources.sources.filter(
          item => normalizeComputerId(item.computerId) === sourceId
        );
        const specs: TogetherSourceSpec[] = [];
        for (const catalog of catalogs) {
          const sk = sourceCatalogKey(source.key, catalog.profileId);
          let bucketId: string | null | undefined;
          if (labelBucket) {
            if (labelBucket.isMissing) {
              bucketId = null;
            } else {
              const sourceLabelId = labelBucket.labelIdBySource.get(sk);
              if (!sourceLabelId) continue;
              bucketId = sourceLabelId;
            }
          }
          const compiled = compileLabelReadForSource({
            view: labelView,
            facets: labelSources.facets,
            source: catalog,
            mode: "list",
            useCommonSortOrder: true,
            ...(bucketId !== undefined ? { bucketId } : {}),
          });
          if (compiled.impossible || compiled.blockedByCatalog) continue;
          const base = buildTogetherComputerFilters(source, scope, baseFilters, {
            profile: catalog.profileId,
          });
          const mergedFilters: SessionListFilters = {
            ...base.filters,
            all_profiles: undefined,
            profile: catalog.profileId || undefined,
            ...compiled.params,
            sort: compiled.params.label_sort_group ? "label" : sortParam,
            ...(labelBucket ? { skip_total: false } : {}),
          };
          specs.push({
            specKey: sk,
            profileId: catalog.profileId,
            source,
            filters: mergedFilters,
            emptyRemoteMatch: base.emptyRemoteMatch,
            labelCatalog: catalog,
          });
        }
        return specs;
      })
    : answeredSources.map(source => ({
        specKey: source.key,
        source,
        ...buildTogetherComputerFilters(source, scope, baseFilters, profile.params),
      }));

  const labelSortFacet =
    hasLabelConstraints && labelView.sortGroup
      ? findFacetByGroupRef(labelSources.facets, labelView.sortGroup)
      : undefined;
  const continuationSignature = buildTogetherContinuationSignature({
    scope,
    shelf: view.shelf,
    sort: view.sort,
    hasLabelConstraints,
    labelBucketKey: labelBucket?.key ?? null,
    querySpecs,
    labelSortFacet,
  });
  const [cursorState, setCursorState] = useState<{
    key: string;
    bySource: Record<string, string[]>;
    failed: Record<string, TogetherLabelSpecFailure>;
  }>({ key: continuationSignature, bySource: {}, failed: {} });
  if (cursorState.key !== continuationSignature) {
    setCursorState({ key: continuationSignature, bySource: {}, failed: {} });
  }
  const extraCursors = cursorState.key === continuationSignature ? cursorState.bySource : {};
  const previousFailed = cursorState.key === continuationSignature ? cursorState.failed : {};

  const slots = buildTogetherPageSlots(querySpecs, extraCursors);
  const slotQueryOptions = slots.map(slot => ({
    ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
    // The Pinned shelf lists the pins alone: no computer's rows are read (#2136).
    enabled:
      enabled &&
      slot.source.read === "ok" &&
      !slot.emptyRemoteMatch &&
      scope !== null &&
      view.shelf !== "pinned",
  }));
  const queries = useQueries({ queries: slotQueryOptions });

  const reconciled =
    hasLabelConstraints && enabled && scope !== null && view.shelf !== "pinned"
      ? reconcileTogetherLabelFailures({
          slots: slots.map(slot => ({
            specKey: slot.specKey,
            cursor: slot.cursor,
            filters: slot.filters,
            active: slot.source.read === "ok" && !slot.emptyRemoteMatch,
          })),
          queries: queries.map((query, index) => ({
            data: query.data,
            isError: query.isError,
            error: query.error,
            dataUpdateCount:
              queryClient?.getQueryState(slotQueryOptions[index]!.queryKey)?.dataUpdateCount ?? 0,
          })),
          previousFailed,
          previousBySource: extraCursors,
        })
      : {
          failed: {} as Record<string, TogetherLabelSpecFailure>,
          bySource: extraCursors,
          changed: false,
        };
  if (hasLabelConstraints && reconciled.changed && cursorState.key === continuationSignature) {
    setCursorState({
      key: continuationSignature,
      bySource: reconciled.bySource,
      failed: reconciled.failed,
    });
  }
  const activeFailed = hasLabelConstraints ? reconciled.failed : {};

  // Observe QueryCache success events for gated head queries so byte-identical page-1
  // recoveries (where TanStack Query structural sharing keeps `query.data` referentially equal)
  // still trigger a re-render and clear the failed/denied gate for the current view.
  const failedHeads: Array<{ specKey: string; hash: string; filters: SessionListFilters }> = [];
  if (queryClient && hasLabelConstraints && enabled) {
    for (let index = 0; index < slots.length; index++) {
      const slot = slots[index]!;
      if (slot.cursor === undefined && slot.specKey in activeFailed) {
        failedHeads.push({
          specKey: slot.specKey,
          hash: hashKey(slotQueryOptions[index]!.queryKey),
          filters: slot.filters,
        });
      }
    }
  }
  const failedHeadMap = new Map(failedHeads.map(item => [item.hash, item]));
  const hasGatedHeads = failedHeadMap.size > 0;
  const onHeadQueryCacheSuccess = useEffectEvent(
    (queryHash: string, queryKey: readonly unknown[]) => {
      const match = failedHeadMap.get(queryHash);
      if (!match || !queryClient) return;
      const data = queryClient.getQueryData<SessionCatalogPageResponse>(queryKey);
      if (!data || !isValidTogetherLabelPage(match.filters, data)) return;
      setCursorState(previous => {
        if (previous.key !== continuationSignature) return previous;
        if (!(match.specKey in previous.failed) && !(match.specKey in previous.bySource)) {
          return previous;
        }
        const nextFailed = { ...previous.failed };
        delete nextFailed[match.specKey];
        const nextBySource = { ...previous.bySource };
        delete nextBySource[match.specKey];
        return { ...previous, bySource: nextBySource, failed: nextFailed };
      });
    }
  );
  useEffect(() => {
    if (!queryClient || !hasGatedHeads) return;
    return queryClient.getQueryCache().subscribe(event => {
      if (event.type !== "updated" || event.action.type !== "success") return;
      onHeadQueryCacheSuccess(event.query.queryHash, event.query.queryKey);
    });
  }, [queryClient, hasGatedHeads]);

  const {
    entries,
    loadingMore,
    initialLoading: pagesInitialLoading,
  } = togetherFlatPages(querySpecs, slots, queries, queryClient, scope, enabled, activeFailed);
  const catalogsLoading =
    enabled &&
    hasLabelConstraints &&
    answeredSources.some(source => {
      if (source.read !== "ok") return false;
      const sourceId = normalizeComputerId(source.key);
      return labelSources.sources.some(
        item => normalizeComputerId(item.computerId) === sourceId && item.status === "loading"
      );
    });
  const initialLoading = pagesInitialLoading || catalogsLoading;

  const { rows, next: nextToLoad } = hasLabelConstraints
    ? labelView.sortGroup
      ? mergeTogetherLabelThreads(entries, {
          facet: labelSortFacet,
          sourceOrder: querySpecs.map(spec => spec.specKey),
        })
      : mergeTogetherThreadUnits(entries, view.sort)
    : mergeTogetherFlatRows(entries, view.sort);
  const handleLoadMore = () => {
    if (!enabled || !nextToLoad?.nextCursor || loadingMore) return;
    const cursorKey = nextToLoad.sourceKey;
    if (!querySpecs.some(spec => spec.specKey === cursorKey)) return;
    if (hasLabelConstraints && cursorKey in activeFailed) return;
    const continuation = slots.findIndex(
      slot => slot.specKey === cursorKey && slot.cursor === nextToLoad.nextCursor
    );
    if (
      !hasLabelConstraints &&
      continuation !== -1 &&
      isFailedTogetherLabelSlot(slots[continuation]!.filters, queries[continuation])
    ) {
      void queries[continuation]?.refetch();
      return;
    }
    setCursorState(previous => {
      const sameKey = previous.key === continuationSignature;
      const base = sameKey ? previous.bySource : {};
      const existing = base[cursorKey] ?? [];
      if (existing.includes(nextToLoad.nextCursor!)) return previous;
      return {
        key: continuationSignature,
        bySource: {
          ...base,
          [cursorKey]: [...existing, nextToLoad.nextCursor!],
        },
        failed: sameKey ? previous.failed : {},
      };
    });
  };

  const { failed, denied, unavailableSpecKeys } = buildTogetherFlatAvailability({
    sources,
    querySpecs,
    slots,
    queries,
    scope,
    enabled,
    includeSourceFailures: !labelBucket,
    hasLabelConstraints,
    failedSpecs: activeFailed,
    onRetrySpec: (specKey, headQuery, headFilters) => {
      setCursorState(previous => {
        if (previous.key !== continuationSignature || !(specKey in previous.bySource)) {
          return previous;
        }
        const nextBySource = { ...previous.bySource };
        delete nextBySource[specKey];
        return { ...previous, bySource: nextBySource };
      });
      if (!headQuery || !headFilters) return;
      void headQuery.refetch().then(result => {
        if (result.isError || !result.data || !isValidTogetherLabelPage(headFilters, result.data)) {
          return;
        }
        setCursorState(previous => {
          if (previous.key !== continuationSignature) return previous;
          if (!(specKey in previous.failed) && !(specKey in previous.bySource)) {
            return previous;
          }
          const nextFailed = { ...previous.failed };
          delete nextFailed[specKey];
          const nextBySource = { ...previous.bySource };
          delete nextBySource[specKey];
          return { ...previous, bySource: nextBySource, failed: nextFailed };
        });
      });
    },
  });
  return {
    answeredSources,
    entries,
    rows,
    initialLoading,
    loadingMore,
    nextToLoad,
    handleLoadMore,
    failed,
    denied,
    unavailableSpecKeys,
  };
}
