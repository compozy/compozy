import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useState } from "react";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionBoardPayload } from "../lib/session-board-contract";
import {
  appendMultiBoardCursor as appendMultiCursor,
  collectLabelSortedBoardEntries,
  resolveMultiBoardPageFailure as resolveMultiBoardFailure,
} from "../lib/session-board-label-merge";
import {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  isLabelConstrainedBoardFilters,
  mergeBoardOrderedEntries,
  pruneMultiBoardCursors,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
} from "../lib/session-board-label-query";
import {
  boardHeadGateQueryOptions,
  filterGatedBoardContinuationSlots,
  retryGatedBoardLabelHead,
} from "../lib/session-board-label-retry";
import {
  hasLoadingBoardLabelCatalog,
  reconcileBoardPagingAndChains,
} from "../lib/session-board-frontier";
import {
  boardFilterSpecsForSource,
  boardFiltersForSource,
  collectBoardShelfEntries,
  hasBoardLabelConstraints,
  resolveBoardLabelSortContext,
  resolveScopedBoardTotal,
  summarizeMultiQuerySlots,
  type BoardSourceFilterSpec,
  type MultiPageSlot,
  type MultiQuerySlotResult,
  type MultiSlotSummary,
} from "../lib/session-board-multi-summary";
import {
  SESSION_BOARD_PAGE_SIZE,
  SESSION_BOARD_REFETCH_MS,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import type { LabelSourcesLookup } from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListSort } from "../lib/session-list-preferences";
import { sessionListShelfFilters } from "../lib/session-list-shelf";
import { mergeTogetherFlatRows } from "../lib/session-list-together";
import { mergeTogetherLabelRows } from "../lib/session-list-together-labels";
import type { SessionListFilters } from "../types";
import {
  buildGatedBoardHeads,
  useBoardLabelGatedHeadRecovery,
} from "./use-board-label-gated-recovery";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionsBoardShelf } from "./use-sessions-board";

export {
  appendMultiCursor,
  boardFilterSpecsForSource,
  boardFiltersForSource,
  pruneMultiBoardCursors,
  resolveMultiBoardFailure,
  summarizeMultiQuerySlots,
  type BoardSourceFilterSpec,
  type MultiPageSlot,
  type MultiQuerySlotResult,
  type MultiSlotSummary,
};

function buildShelfSlots(
  answered: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  shelfFilters: SessionListFilters,
  localLens: ProfileScopeParams,
  activeCursors: Readonly<Record<string, string[]>>,
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
) {
  const sortContext = resolveBoardLabelSortContext(answered, localLens, labelView, labelSources);
  const slots: MultiPageSlot[] = [];
  for (let index = 0; index < answered.length; index++) {
    const source = answered[index]!;
    const specs = boardFilterSpecsForSource(
      source,
      scope,
      shared,
      localLens,
      labelView,
      labelSources,
      sortContext.useCommonSortOrder,
      undefined,
      sortContext
    );
    for (const spec of specs) {
      const filters: SessionListFilters = {
        ...spec.filters,
        ...shelfFilters,
        limit: SESSION_BOARD_PAGE_SIZE,
      };
      const cursorKey = spec.specKey ?? source.key;
      const base = {
        specKey: cursorKey,
        profileId: spec.profileId,
        catalogRevision: spec.catalogRevision,
        source,
        sourceIndex: index,
        emptyRemoteMatch: spec.emptyRemoteMatch,
      };
      slots.push({ ...base, filters: { ...filters, skip_total: false }, cursor: undefined });
      if (!(cursorKey in activeFailed)) {
        for (const cursor of activeCursors[cursorKey] ?? []) {
          slots.push({ ...base, filters: { ...filters, skip_total: true }, cursor });
        }
      }
    }
  }
  return slots;
}

/**
 * Multi-computer (or multi-profile) Archive or Later shelf with cursor pagination across answered
 * sources and 15s polling on local daemons (`Opus 7`, `Opus 12`, `Astra 13`, `Astra 14`).
 */
export function useMultiComputerBoardShelf(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams,
  shelf: "archive" | "later",
  enabled: boolean,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
): SessionsBoardShelf | undefined {
  const queryClient = useContext(QueryClientContext);
  const gateStore = useLabeledCatalogGateStore(queryClient);
  const unlabeledDenialStore = useUnlabeledCatalogDenialStore(queryClient, enabled);
  const shelfFilters = sessionListShelfFilters(shelf);
  const answered =
    enabled && scope !== null
      ? sources.filter(source => source.read === "ok" || source.read === "offline")
      : [];
  const resetKey = JSON.stringify([
    scope,
    shared,
    localLens,
    shelf,
    labelView,
    answered.map(s => [s.key, s.read, s.matchedWorkspaceIds]),
    labelSources?.sources.map(s => `${s.computerId}:${s.profileId}:${s.revision}:${s.status}`),
  ]);
  const [pagingState, setPagingState] = useState<BoardLabelPagingState>(() =>
    emptyBoardLabelPagingState(resetKey)
  );
  if (pagingState.resetKey !== resetKey) {
    setPagingState(emptyBoardLabelPagingState(resetKey));
  }
  const activePaging =
    pagingState.resetKey === resetKey ? pagingState : emptyBoardLabelPagingState(resetKey);
  const activeCursors = activePaging.cursors;

  const slots = filterGatedBoardContinuationSlots(
    buildShelfSlots(
      answered,
      scope,
      shared,
      shelfFilters,
      localLens,
      activeCursors,
      activePaging.failed,
      labelView,
      labelSources
    ),
    gateStore,
    slot => slot.source.key
  );
  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(slot.source.isLocal ? { refetchInterval: SESSION_BOARD_REFETCH_MS } : {}),
      ...boardHeadGateQueryOptions(gateStore, slot.filters, slot.cursor, slot.source.key),
      enabled: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
    })),
  });
  const paging = reconcileBoardPagingAndChains({
    slotEntries: slots.map(slot => ({
      key: slot.specKey ?? slot.source.key,
      computerId: slot.source.key,
      cursor: slot.cursor,
      filters: slot.filters,
      active: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
      offline: slot.source.read === "offline" && !slot.emptyRemoteMatch && scope !== null,
      labelConstrained: isLabelConstrainedBoardFilters(slot.filters),
    })),
    queries: queries.map(q => ({
      data: q.data,
      isError: q.isError,
      isFetching: q.isFetching,
      error: q.error,
    })),
    previousFailed: activePaging.failed,
    previousCursors: activeCursors,
    gateStore,
    unlabeledDenialStore,
  });
  if (paging.changed && pagingState.resetKey === resetKey) {
    setPagingState({ resetKey, cursors: paging.cursors, failed: paging.localFailed });
  }
  const { headEntries, effectiveFailed, restartingKeys } = paging;

  useBoardLabelGatedHeadRecovery({
    queryClient,
    resetKey,
    gatedHeads:
      queryClient && enabled && scope !== null
        ? buildGatedBoardHeads(headEntries, effectiveFailed)
        : [],
    restartingHeads:
      queryClient && enabled && scope !== null
        ? buildGatedBoardHeads(headEntries, restartingKeys)
        : [],
    onNetworkSuccess: (entry, data) => {
      setPagingState(prev =>
        applyBoardLabelRetryResult({
          prev,
          capturedResetKey: resetKey,
          key: entry.key,
          filters: entry.filters,
          result: { isError: false, data },
        })
      );
    },
  });

  if (!enabled) return undefined;

  const labelConstrained = hasBoardLabelConstraints(labelView);
  const summary = summarizeMultiQuerySlots(slots, queries, effectiveFailed, restartingKeys);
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
      ? mergeBoardOrderedEntries({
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
        })
      : null;
  const flatMerge =
    !frontiersKnown || labelMerge
      ? null
      : labelConstrained
        ? mergeTogetherLabelRows(entries, sort)
        : mergeTogetherFlatRows(entries, sort);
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
          retryGatedBoardLabelHead({
            gateStore,
            computerId: slot.source.key,
            key,
            filters: slot.filters,
            capturedResetKey,
            refetch: () => query.refetch(),
            setPagingState,
          });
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
