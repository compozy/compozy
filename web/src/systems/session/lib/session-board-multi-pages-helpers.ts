import { type Locale, getLocale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionsBoardShelf } from "../hooks/use-sessions-board";
import type { SessionBoardPayload } from "./session-board-contract";
import { hasLoadingBoardLabelCatalog } from "./session-board-frontier";
import {
  appendMultiBoardCursor as appendMultiCursor,
  collectLabelSortedBoardEntries,
  resolveMultiBoardPageFailure as resolveMultiBoardFailure,
} from "./session-board-label-merge";
import {
  emptyBoardLabelPagingState,
  isLabelConstrainedBoardFilters,
  mergeBoardOrderedEntries,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
} from "./session-board-label-query";
import { retryGatedBoardLabelHead } from "./session-board-label-retry";
import type { TogetherColumnSlot } from "./session-board-multi-specs";
import {
  collectBoardShelfEntries,
  hasBoardLabelConstraints,
  resolveBoardLabelSortContext,
  resolveScopedBoardTotal,
  summarizeMultiQuerySlots,
  type BoardStatusLaneBucket,
  type MultiPageSlot,
  type MultiQuerySlotResult,
} from "./session-board-multi-summary";
import type { LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import type { LabelSourcesLookup } from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import type { SessionListSort } from "./session-list-preferences";
import { mergeTogetherFlatRows } from "./session-list-together";
import { mergeTogetherLabelRows } from "./session-list-together-labels";
import type { SessionListFilters } from "../types";

export function buildMultiBoardShelfSlotEntries(
  slots: readonly MultiPageSlot[],
  enabled: boolean,
  scope: DataScope | null
) {
  return slots.map(slot => ({
    key: slot.specKey ?? slot.source.key,
    computerId: slot.source.key,
    cursor: slot.cursor,
    filters: slot.filters,
    active: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
    offline: slot.source.read === "offline" && !slot.emptyRemoteMatch && scope !== null,
    labelConstrained: isLabelConstrainedBoardFilters(slot.filters),
  }));
}

export function assembleMultiBoardShelfResult(
  input: {
    sources: readonly ComputerSessionsSource[];
    answered: readonly ComputerSessionsSource[];
    scope: DataScope | null;
    shared: SessionListFilters;
    localLens: ProfileScopeParams;
    shelf: "archive" | "later";
    slots: readonly MultiPageSlot[];
    queries: readonly MultiQuerySlotResult[];
    effectiveFailed: Readonly<Record<string, BoardSpecFailureState>>;
    restartingKeys: ReadonlySet<string>;
    queryClient: QueryClient | undefined;
    gateStore: LabeledCatalogGateStore | null;
    resetKey: string;
    setPagingState: (updater: (prev: BoardLabelPagingState) => BoardLabelPagingState) => void;
    labelView?: SessionLabelViewState;
    labelSources?: LabelSourcesLookup;
  },
  locale: Locale = getLocale()
): SessionsBoardShelf {
  const {
    sources,
    answered,
    scope,
    shared,
    localLens,
    shelf,
    slots,
    queries,
    effectiveFailed,
    restartingKeys,
    queryClient,
    gateStore,
    resetKey,
    setPagingState,
    labelView,
    labelSources,
  } = input;
  const labelConstrained = hasBoardLabelConstraints(labelView);
  const summary = summarizeMultiQuerySlots(slots, queries, effectiveFailed, restartingKeys, locale);
  const collected = collectBoardShelfEntries({
    answered,
    slots,
    summary,
    queryClient,
    shelf,
    labelConstrained,
  });
  const scopedTotals = labelConstrained
    ? resolveScopedBoardTotal({
        summary,
        allSources: sources,
        slots,
        localLens,
        labelSources,
      })
    : { total: collected.total, hasTotal: collected.hasTotal };
  const frontiersKnown =
    !labelConstrained ||
    (summary.allFrontiersKnown &&
      !hasLoadingBoardLabelCatalog(sources, localLens, labelSources, scope?.kind === "project"));
  const { entries } = collected;
  const total = scopedTotals.total;
  const hasTotal = frontiersKnown && scopedTotals.hasTotal;
  const sort: SessionListSort =
    shared.sort === "created" || shared.sort === "attention" || shared.sort === "name"
      ? shared.sort
      : "last_activity";
  const labelMerge =
    frontiersKnown && labelView?.sortGroup && labelSources
      ? mergeBoardOrderedEntries(
          {
            entries: collectLabelSortedBoardEntries({
              slots,
              sessionsBySpec: summary.sessionsBySpec,
              lastPageBySpec: summary.lastPageBySpec,
              pendingHeadSpecs: summary.pendingHeadSpecs,
              queryClient,
            }),
            sortGroup: labelView.sortGroup,
            facets: labelSources.facets,
            sortFacet: resolveBoardLabelSortContext(answered, localLens, labelView, labelSources)
              .sortFacet,
            boardSort: sort,
          },
          locale
        )
      : null;
  const flatMerge =
    !frontiersKnown || labelMerge
      ? null
      : labelConstrained
        ? mergeTogetherLabelRows(entries, sort, locale)
        : mergeTogetherFlatRows(entries, sort, locale);
  const allSessions = !frontiersKnown
    ? []
    : labelMerge
      ? labelMerge.sessions
      : flatMerge!.rows.map(row => row.session as SessionBoardPayload);
  const nextBucketKey = !frontiersKnown
    ? null
    : labelMerge
      ? (labelMerge.nextTarget?.specKey ?? null)
      : (flatMerge!.next?.sourceKey ?? flatMerge!.next?.computerId ?? null);
  const nextCursor = !frontiersKnown
    ? null
    : labelMerge
      ? (labelMerge.nextTarget?.cursor ?? null)
      : (flatMerge!.next?.nextCursor ?? null);
  const failure = resolveMultiBoardFailure(summary, allSessions.length);

  return {
    sessions: allSessions,
    loading: (summary.initialLoading || !frontiersKnown) && allSessions.length === 0,
    failure,
    retrying: failure !== null && summary.fetching,
    fetching: summary.fetching,
    hasMore: nextBucketKey !== null && nextCursor !== null,
    loadingMore: summary.loadingMore,
    loadMore: () => {
      if (
        !nextBucketKey ||
        !nextCursor ||
        summary.loadingMore ||
        nextBucketKey in effectiveFailed
      ) {
        return;
      }
      setPagingState(prev => {
        const base = prev.resetKey === resetKey ? prev : emptyBoardLabelPagingState(resetKey);
        if (nextBucketKey in base.failed) return base;
        const next = appendMultiCursor(base, resetKey, nextBucketKey, nextCursor);
        return { ...base, cursors: next.cursors };
      });
    },
    retry: () => {
      const capturedResetKey = resetKey;
      for (const idx of summary.retryableSlotIndices) {
        const slot = slots[idx];
        const query = queries[idx];
        if (!slot || slot.source.read !== "ok" || slot.emptyRemoteMatch || !query) continue;
        const key = slot.specKey ?? slot.source.key;
        if (key in effectiveFailed) {
          retryGatedBoardLabelHead(
            {
              gateStore,
              computerId: slot.source.key,
              key,
              filters: slot.filters,
              capturedResetKey,
              refetch: () => query.refetch(),
              setPagingState,
            },
            locale
          );
        } else {
          void query.refetch();
        }
      }
    },
    total: hasTotal ? total : undefined,
    count: hasTotal ? total : undefined,
    deniedSpecs: summary.deniedSpecs,
  };
}

export function buildTogetherBoardResetKey(input: {
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  labelView?: SessionLabelViewState;
  bucket?: BoardStatusLaneBucket;
  answered: readonly ComputerSessionsSource[];
  labelSources?: LabelSourcesLookup;
}): string {
  const { scope, shared, localLens, labelView, bucket, answered, labelSources } = input;
  const labelViewKey = labelView
    ? [
        labelView.include,
        labelView.exclude,
        labelView.withoutGroups,
        labelView.unlabeled,
        labelView.groupBy,
        labelView.columnGroup,
        labelView.sortGroup,
      ]
    : null;
  return JSON.stringify([
    scope,
    shared,
    localLens,
    labelViewKey,
    bucket ? [bucket.key, bucket.isMissing, [...bucket.labelIdBySource.entries()]] : null,
    answered.map(s => [s.key, s.read, s.matchedWorkspaceIds]),
    labelSources?.sources.map(
      src => `${src.computerId}:${src.profileId}:${src.revision}:${src.status}`
    ),
  ]);
}

export function buildTogetherBoardSlotEntries(
  slots: readonly TogetherColumnSlot[],
  enabled: boolean,
  scope: DataScope | null
) {
  return slots.map(slot => {
    const eligible = slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null;
    return {
      key: `${slot.columnId}:${slot.specKey ?? slot.source.key}`,
      computerId: slot.source.key,
      cursor: slot.cursor,
      filters: slot.filters,
      active: enabled && eligible,
      paused: !enabled && eligible,
      offline: slot.source.read === "offline" && !slot.emptyRemoteMatch && scope !== null,
      labelConstrained: isLabelConstrainedBoardFilters(slot.filters),
    };
  });
}

export function partitionTogetherBoardFailedSpecs(
  effectiveFailed: Readonly<Record<string, BoardSpecFailureState>>
): { failedSpecs: Set<string>; deniedSpecs: Set<string> } {
  const failedSpecs = new Set<string>();
  const deniedSpecs = new Set<string>();
  for (const [bucketKey, state] of Object.entries(effectiveFailed)) {
    const colon = bucketKey.indexOf(":");
    const specKey = colon >= 0 ? bucketKey.slice(colon + 1) : bucketKey;
    if (state.kind === "denied") deniedSpecs.add(specKey);
    else failedSpecs.add(specKey);
  }
  return { failedSpecs, deniedSpecs };
}

export function retryTogetherBoardLabelSpec(
  input: {
    gateStore: LabeledCatalogGateStore | null;
    bucketKey: string;
    computerId: ComputerId;
    filters: SessionListFilters;
    capturedResetKey: string;
    query: MultiQuerySlotResult;
    setPagingState: (updater: (prev: BoardLabelPagingState) => BoardLabelPagingState) => void;
  },
  locale: Locale = getLocale()
) {
  const { gateStore, bucketKey, computerId, filters, capturedResetKey, query, setPagingState } =
    input;
  retryGatedBoardLabelHead(
    {
      gateStore,
      computerId,
      key: bucketKey,
      filters,
      capturedResetKey,
      refetch: () => query.refetch(),
      setPagingState,
    },
    locale
  );
}
