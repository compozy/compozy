import { QueryClientContext, useQueries } from "@tanstack/react-query";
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
import { LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS } from "../lib/session-labeled-head-denial";
import { findFacetByGroupRef, sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
} from "../lib/session-labels-query-model";
import { sessionListSortParam } from "../lib/session-list-preferences";
import {
  buildTogetherComputerFilters,
  buildTogetherPageSlots,
  mergeTogetherFlatRows,
  mergeTogetherThreadUnits,
} from "../lib/session-list-together";
import {
  buildTogetherFlatPages,
  type TogetherFlatSourceSpec,
} from "../lib/session-list-together-pages";
import {
  hasPendingTogetherDiscovery,
  isLabelConstrainedTogetherRead,
} from "../lib/session-together-frontier";
import {
  buildTogetherContinuationSignature,
  buildTogetherFlatAvailability,
  isDeniedLabelReadError,
  isFailedTogetherLabelSlot,
  mergeTogetherLabelThreads,
  type TogetherLabelSpecFailure,
} from "../lib/session-list-together-labels";
import type { SessionListFilters } from "../types";
import type { SessionListViewModel } from "./session-list-view-types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

export interface TogetherLabelBucketTarget {
  key: string;
  isMissing: boolean;
  labelIdBySource: ReadonlyMap<string, string | null>;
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
    isLabelConstrainedTogetherRead({
      labelView,
      hasLabelBucket: labelBucket !== undefined,
      includeGroupBy: true,
    });
  const baseFilters: SessionListFilters = {
    ...(hasLabelConstraints ? stripLabelQueryParams(view.groupFilters) : view.groupFilters),
    sort: sortParam,
  };

  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );
  const querySpecs: TogetherFlatSourceSpec[] = hasLabelConstraints
    ? answeredSources.flatMap(source => {
        const sourceId = normalizeComputerId(source.key);
        const catalogs = labelSources.sources.filter(
          item => normalizeComputerId(item.computerId) === sourceId
        );
        const specs: TogetherFlatSourceSpec[] = [];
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
  // failures persist across remounts, second windows, sort switches, offline fallbacks, and
  // manual setQueryData writes until a genuine valid network head response settles.
  const gateStore = useLabeledCatalogGateStore(queryClient, hasLabelConstraints);
  const unlabeledDenialStore = useUnlabeledCatalogDenialStore(queryClient, !hasLabelConstraints);
  const gateBySpec = new Map<string, { headHash: string; entry: LabeledCatalogGateEntry | null }>();
  const offlineDeniedSpecs = new Set<string>();
  if (hasLabelConstraints && gateStore && scope !== null && view.shelf !== "pinned") {
    for (const spec of querySpecs) {
      if (spec.emptyRemoteMatch) continue;
      if (spec.source.read === "offline") {
        if (gateStore.isDeniedForOfflineFallback(spec.filters, spec.source.key)) {
          offlineDeniedSpecs.add(spec.specKey);
        }
        continue;
      }
      if (spec.source.read !== "ok") continue;
      const headHash = labeledCatalogPageHeadHash(spec.filters, spec.source.key);
      if (headHash) {
        gateBySpec.set(spec.specKey, {
          headHash,
          entry: gateStore.getForFilters(spec.filters, spec.source.key),
        });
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
    const barrierBlocked =
      hasLabelConstraints &&
      gateEntry === null &&
      Boolean(gateStore?.isPageBlockedByHeadBarrier(slot.filters, slot.cursor, slot.source.key));
    // The Pinned shelf lists the pins alone: no computer's rows are read (#2136).
    const canFetch =
      enabled &&
      slot.source.read === "ok" &&
      !slot.emptyRemoteMatch &&
      scope !== null &&
      view.shelf !== "pinned";
    return {
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(gateEntry !== null
        ? LABELED_CATALOG_GATED_QUERY_OPTIONS
        : barrierBlocked
          ? LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS
          : {}),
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
  if (scope !== null && view.shelf !== "pinned") {
    if (hasLabelConstraints) {
      for (const specKey of offlineDeniedSpecs) {
        activeFailed[specKey] = { kind: "denied" };
      }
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
        if (gateStore?.isPageBlockedByHeadBarrier(slot.filters, slot.cursor, slot.source.key)) {
          activeFailed[slot.specKey] = { kind: "denied" };
          continue;
        }
        if (!enabled && !query?.isError) continue;
        if (!isFailedTogetherLabelSlot(slot.filters, query)) continue;
        activeFailed[slot.specKey] = {
          kind: isDeniedLabelReadError(query?.error) ? "denied" : "error",
        };
      }
    } else if (enabled) {
      // _spec.md:225 & _uiux.md:80: access denial (403) on any page immediately purges cached data
      // and keeps that source denied without Retry across 503 polls and offline transitions until
      // a genuine post-403 authorized 200 head settles.
      const emptyRemoteSources = new Set<string>();
      for (const spec of querySpecs) {
        if (spec.emptyRemoteMatch) emptyRemoteSources.add(spec.source.key);
      }
      for (const source of sources) {
        if (emptyRemoteSources.has(source.key)) continue;
        if (source.read === "denied" || unlabeledDenialStore?.isDenied(source.key)) {
          activeFailed[source.key] = { kind: "denied" };
        }
      }
      for (let index = 0; index < slots.length; index++) {
        const slot = slots[index]!;
        const query = queries[index];
        if (slot.source.read !== "ok" || slot.emptyRemoteMatch) continue;
        if (query?.isError && isDeniedLabelReadError(query.error)) {
          activeFailed[slot.specKey] = { kind: "denied" };
        }
      }
    }
  }

  const canReadOnline = enabled && scope !== null && view.shelf !== "pinned";
  const discoveryPending =
    canReadOnline &&
    hasLabelConstraints &&
    hasPendingTogetherDiscovery({
      sources,
      localLens: profile.params,
      labelCatalogs: labelSources.sources,
      projectScoped: scope?.kind === "project",
    });
  const {
    entries,
    loadingMore,
    initialLoading: pagesInitialLoading,
    frontiersKnown,
    rebuiltCursors,
  } = buildTogetherFlatPages({
    querySpecs,
    slots,
    queries,
    queryClient,
    scope,
    enabled,
    canReadOnline,
    hasLabelConstraints,
    discoveryPending,
    failedSpecs: activeFailed,
  });

  if (cursorState.key === continuationSignature) {
    let nextBySource: Record<string, string[]> | null = null;
    for (const specKey of Object.keys(extraCursors)) {
      const failure = activeFailed[specKey];
      if (!failure) continue;
      if (!hasLabelConstraints && failure.kind !== "denied") continue;
      nextBySource ??= { ...extraCursors };
      delete nextBySource[specKey];
    }
    if (hasLabelConstraints) {
      for (const [specKey, nextCursors] of Object.entries(rebuiltCursors)) {
        if (specKey in activeFailed) continue;
        const current = (nextBySource ?? extraCursors)[specKey] ?? [];
        if (
          current.length !== nextCursors.length ||
          current.some((cursor, idx) => cursor !== nextCursors[idx])
        ) {
          nextBySource ??= { ...extraCursors };
          if (nextCursors.length === 0) delete nextBySource[specKey];
          else nextBySource[specKey] = nextCursors;
        }
      }
    }
    if (nextBySource !== null) {
      setCursorState({ key: continuationSignature, bySource: nextBySource });
    }
  }
  const initialLoading = pagesInitialLoading || discoveryPending;

  const { rows, next: nextToLoad } =
    hasLabelConstraints && !frontiersKnown
      ? { rows: [], next: null }
      : hasLabelConstraints
        ? labelView?.sortGroup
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
    if (cursorKey in activeFailed) return;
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
