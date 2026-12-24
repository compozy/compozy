import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { LABELED_CATALOG_GATED_QUERY_OPTIONS } from "../lib/session-labeled-catalog-gate";
import { findFacetByGroupRef } from "../lib/session-labels-model";
import { stripLabelQueryParams } from "../lib/session-labels-query-model";
import { sessionListSortParam } from "../lib/session-list-preferences";
import { buildTogetherPageSlots } from "../lib/session-list-together";
import {
  buildTogetherFlatGateState,
  buildTogetherFlatQuerySpecs,
  computeNextTogetherCursors,
  evaluateTogetherFlatActiveFailed,
  mergeTogetherFlatSelection,
} from "../lib/session-list-together-flat-pages-helpers";
import {
  buildTogetherContinuationSignature,
  buildTogetherFlatAvailability,
  isFailedTogetherLabelSlot,
} from "../lib/session-list-together-labels";
import { buildTogetherFlatPages } from "../lib/session-list-together-pages";
import {
  hasPendingTogetherDiscovery,
  isLabelConstrainedTogetherRead,
} from "../lib/session-together-frontier";
import type { SessionListFilters } from "../types";
import { sessionListShelfListsAlone } from "../lib/session-list-shelf";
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
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const profile = useProfileReadScope();
  const sortParam = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const { labelView, labelSources } = view;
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
  const querySpecs = buildTogetherFlatQuerySpecs({
    hasLabelConstraints,
    answeredSources,
    labelSources,
    labelView,
    labelBucket,
    scope,
    baseFilters,
    sortParam,
    profileParams: profile.params,
  });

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
  const { gateBySpec, offlineDeniedSpecs, unblockedCursors } = buildTogetherFlatGateState({
    hasLabelConstraints,
    gateStore,
    scope,
    shelf: view.shelf,
    querySpecs,
    extraCursors,
  });

  const slots = buildTogetherPageSlots(querySpecs, unblockedCursors);
  const queries = useQueries({
    queries: slots.map(slot => {
      const gateEntry = hasLabelConstraints ? (gateBySpec.get(slot.specKey)?.entry ?? null) : null;
      // The Pinned and Always-on shelves list their read alone: no computer's rows are read.
      const canFetch =
        enabled &&
        slot.source.read === "ok" &&
        !slot.emptyRemoteMatch &&
        scope !== null &&
        !sessionListShelfListsAlone(view.shelf);
      return {
        ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
        // `#846`: denied readers keep main recovery triggers; only retryable (503) awaits user Retry.
        ...(gateEntry?.kind === "retryable" ? LABELED_CATALOG_GATED_QUERY_OPTIONS : {}),
        enabled: !canFetch ? false : gateEntry?.kind === "retryable" ? false : true,
      };
    }),
  });

  const activeFailed = evaluateTogetherFlatActiveFailed(
    {
      scope,
      shelf: view.shelf,
      enabled,
      hasLabelConstraints,
      sources,
      querySpecs,
      slots,
      queries,
      gateBySpec,
      offlineDeniedSpecs,
      unlabeledDenialStore,
    },
    locale
  );

  const canReadOnline = enabled && scope !== null && !sessionListShelfListsAlone(view.shelf);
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
  } = buildTogetherFlatPages(
    {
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
    },
    locale
  );

  const nextBySource = computeNextTogetherCursors({
    sameKey: cursorState.key === continuationSignature,
    extraCursors,
    activeFailed,
    hasLabelConstraints,
    rebuiltCursors,
  });
  if (nextBySource !== null) {
    setCursorState({ key: continuationSignature, bySource: nextBySource });
  }
  const initialLoading = pagesInitialLoading || discoveryPending;

  const { rows, next: nextToLoad } = mergeTogetherFlatSelection(
    {
      hasLabelConstraints,
      frontiersKnown,
      sortGroup: labelView?.sortGroup,
      entries,
      labelSortFacet,
      querySpecs,
      sort: view.sort,
    },
    locale
  );
  const handleLoadMore = () => {
    if (!enabled || !nextToLoad?.nextCursor || loadingMore) return;
    const cursorKey = nextToLoad.sourceKey;
    if (!querySpecs.some(spec => spec.specKey === cursorKey) || cursorKey in activeFailed) return;
    const continuation = slots.findIndex(
      slot => slot.specKey === cursorKey && slot.cursor === nextToLoad.nextCursor
    );
    if (
      !hasLabelConstraints &&
      continuation !== -1 &&
      isFailedTogetherLabelSlot(slots[continuation]!.filters, queries[continuation], locale)
    ) {
      void queries[continuation]?.refetch();
      return;
    }
    setCursorState(previous => {
      const base = previous.key === continuationSignature ? previous.bySource : {};
      const existing = base[cursorKey] ?? [];
      if (existing.includes(nextToLoad.nextCursor!)) return previous;
      return {
        key: continuationSignature,
        bySource: { ...base, [cursorKey]: [...existing, nextToLoad.nextCursor!] },
      };
    });
  };

  const { failed, denied, unavailableSpecKeys } = buildTogetherFlatAvailability(
    {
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
          const pruned = { ...previous.bySource };
          delete pruned[specKey];
          return { ...previous, bySource: pruned };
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
    },
    locale
  );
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
