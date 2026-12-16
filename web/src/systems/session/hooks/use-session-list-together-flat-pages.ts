import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import {
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateEntry,
} from "../lib/session-labeled-catalog-gate";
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
  isDeniedLabelReadError,
  isFailedTogetherLabelSlot,
  isValidTogetherLabelPage,
  mergeTogetherLabelThreads,
  type TogetherLabelSpecFailure,
} from "../lib/session-list-together-labels";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import type { SessionListViewModel } from "./session-list-view-types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";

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
  }>({ key: continuationSignature, bySource: {} });
  if (cursorState.key !== continuationSignature) {
    setCursorState({ key: continuationSignature, bySource: {} });
  }
  const extraCursors = cursorState.key === continuationSignature ? cursorState.bySource : {};

  // Subscribe to the shared QueryClient-scoped labeled catalog gate so 403/503 continuation
  // failures persist across remounts, second windows, filter toggles A->B->A, and manual
  // setQueryData writes until a genuine valid network head response settles.
  const gateStore = useLabeledCatalogGateStore(queryClient, hasLabelConstraints);
  const gateBySpec = new Map<string, { headHash: string; entry: LabeledCatalogGateEntry | null }>();
  if (hasLabelConstraints && gateStore && scope !== null && view.shelf !== "pinned") {
    for (const spec of querySpecs) {
      if (spec.source.read !== "ok" || spec.emptyRemoteMatch) continue;
      const headHash = labeledCatalogPageHeadHash(spec.filters, spec.source.key);
      if (headHash) {
        gateBySpec.set(spec.specKey, { headHash, entry: gateStore.get(headHash) });
      }
    }
  }

  const unblockedCursors: Record<string, string[]> = {};
  for (const [specKey, cursors] of Object.entries(extraCursors)) {
    if (gateBySpec.get(specKey)?.entry == null) {
      unblockedCursors[specKey] = cursors;
    }
  }

  const slots = buildTogetherPageSlots(querySpecs, unblockedCursors);
  const slotQueryOptions = slots.map(slot => {
    const gateEntry = hasLabelConstraints ? (gateBySpec.get(slot.specKey)?.entry ?? null) : null;
    // The Pinned shelf lists the pins alone: no computer's rows are read (#2136).
    const canFetch =
      enabled &&
      slot.source.read === "ok" &&
      !slot.emptyRemoteMatch &&
      scope !== null &&
      view.shelf !== "pinned";
    return {
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(gateEntry !== null ? LABELED_CATALOG_GATED_QUERY_OPTIONS : {}),
      enabled: !canFetch
        ? false
        : gateEntry === null
          ? true
          : gateEntry.kind === "denied"
            ? (query: { state: { isInvalidated: boolean } }) => query.state.isInvalidated
            : false,
    };
  });
  const queries = useQueries({ queries: slotQueryOptions });

  const activeFailed: Record<string, TogetherLabelSpecFailure> = {};
  if (hasLabelConstraints && scope !== null && view.shelf !== "pinned") {
    for (const [specKey, gate] of gateBySpec) {
      if (gate.entry) {
        activeFailed[specKey] = { kind: gate.entry.kind === "denied" ? "denied" : "error" };
      }
    }
    for (let index = 0; index < slots.length; index++) {
      const slot = slots[index]!;
      const query = queries[index];
      if (slot.source.read !== "ok" || slot.emptyRemoteMatch) continue;
      if (slot.specKey in activeFailed) continue;
      if (!enabled && !query?.isError) continue;
      if (!isFailedTogetherLabelSlot(slot.filters, query)) continue;
      activeFailed[slot.specKey] = {
        kind: isDeniedLabelReadError(query?.error) ? "denied" : "error",
      };
    }
  }

  const hasStaleFailedCursors =
    hasLabelConstraints &&
    cursorState.key === continuationSignature &&
    Object.keys(extraCursors).some(specKey => specKey in activeFailed);
  if (hasStaleFailedCursors) {
    const pruned: Record<string, string[]> = {};
    for (const [specKey, cursors] of Object.entries(extraCursors)) {
      if (!(specKey in activeFailed)) pruned[specKey] = cursors;
    }
    setCursorState({ key: continuationSignature, bySource: pruned });
  }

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
      const gateInfo = gateBySpec.get(specKey);
      if (gateInfo?.entry && gateStore) {
        if (!gateStore.markRetrying(gateInfo.headHash)) return;
        void headQuery.refetch().then(result => {
          gateStore.applyRetryOutcome(gateInfo.headHash, result, headFilters);
        });
        return;
      }
      void headQuery.refetch();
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
