import { useContext, useState } from "react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import {
  buildGatedBoardHeads,
  useBoardLabelGatedHeadRecovery,
} from "./use-board-label-gated-recovery";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionBoardLabelColumnIdentity } from "../lib/session-board-label-columns";
import {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  isHeadConfirmedZeroBucket,
  mergeBoardOrderedEntries,
  resolveBoardLabelColumnPaneTotalCount,
  scopeLabelBoardFilters,
  serializeMatchedWorkspaces,
  type BoardLabelPagingState,
  type HeadBucketStatus,
} from "../lib/session-board-label-query";
import {
  boardHeadGateQueryOptions,
  filterGatedBoardContinuationSlots,
  retryGatedBoardLabelHead,
} from "../lib/session-board-label-retry";
import {
  buildBoardLabelColumnMergeEntries,
  reconcileBoardPagingAndChains,
} from "../lib/session-board-frontier";
import { resolveBoardLabelSortContextForCatalogs } from "../lib/session-board-multi-specs";
import { isValidSessionCatalogPageLabelContract } from "../lib/session-catalog-label-contract";
import {
  SESSION_BOARD_PAGE_SIZE,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import { isLabeledCatalogDeniedForOfflineFallback } from "../lib/session-labeled-catalog-gate";
import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  projectSortOrderForSource,
  type CompiledSourceLabelRead,
} from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "../lib/session-labels-types";
import { sessionBoardSort, type SessionListSort } from "../lib/session-list-preferences";
import { readCachedOfflineThreadsForComputer } from "../lib/session-offline-catalog";
import { withSessionsComputer } from "../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../types";

export interface UseBoardLabelColumnPaneInput {
  column: SessionBoardLabelColumnIdentity;
  collapsed: boolean;
  scope: DataScope | null;
  sourceCatalog: SessionLabelSourcesModel["sources"][number] | undefined;
  activeSources?: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
  boardSort?: SessionListSort;
  together?: boolean;
}

/**
 * Per-column data model for Kanban label columns: enforces project boundaries,
 * `Sort by → Labels` common-order merge & limiting-source paging, projection validation,
 * offline eligibility, and head-confirmed empty-bucket suppression.
 */
export function useBoardLabelColumnPaneData(props: UseBoardLabelColumnPaneInput) {
  const {
    column,
    collapsed,
    scope,
    sourceCatalog,
    activeSources,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    headStatusBySource,
    boardSort = "last_activity",
  } = props;
  const queryClient = useContext(QueryClientContext);
  const gateStore = useLabeledCatalogGateStore(queryClient);
  const sources =
    activeSources && activeSources.length > 0
      ? activeSources
      : sourceCatalog
        ? [sourceCatalog]
        : [];
  const settledCatalogs = sources.filter(src => src.status !== "loading");
  const sortContext = resolveBoardLabelSortContextForCatalogs(
    settledCatalogs,
    labelSources.facets,
    labelView.sortGroup
  );
  const effectiveBoardSort = sessionBoardSort(boardSort);
  const sourcePlans = sources.map(src => {
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    const localBucketId = column.bucketId === null ? null : (column.sourceLabelId.get(sk) ?? null);
    const compiledRaw = compileLabelReadForSource({
      view: labelView,
      facets: labelSources.facets,
      source: src,
      mode: "board",
      useCommonSortOrder: false,
      bucketId: localBucketId,
    });
    const sortOrder =
      sortContext.useCommonSortOrder && sortContext.sortFacet && compiledRaw.sourceSortGroupId
        ? projectSortOrderForSource(sortContext.sortFacet, src, compiledRaw.sourceSortGroupId)
        : [];
    const compiled: CompiledSourceLabelRead =
      sortOrder.length > 0
        ? {
            ...compiledRaw,
            params: { ...compiledRaw.params, label_sort_order: sortOrder },
          }
        : compiledRaw;
    const scoped = scopeLabelBoardFilters({
      source: src,
      scope,
      matchedWorkspaceIdsByComputer,
      baseFilters,
      compiled,
      extra: {
        limit: SESSION_BOARD_PAGE_SIZE,
        label_view: "threads",
        ...(compiled.params.label_sort_group ? {} : { sort: effectiveBoardSort }),
      },
    });
    const head = headStatusBySource?.get(sk);
    const headConfirmedZero = isHeadConfirmedZeroBucket(
      head,
      localBucketId,
      column.bucketId === null
    );
    const waitingForHead = Boolean(head && !head.settled && !head.error);
    const eligibleWhenOpen =
      scope !== null &&
      src.status === "ok" &&
      !compiled.impossible &&
      !compiled.blockedByCatalog &&
      scoped.workspaceMatchState === "matched" &&
      (column.bucketId === null || localBucketId !== null) &&
      !headConfirmedZero &&
      !waitingForHead &&
      !head?.error;
    const enabled = !collapsed && eligibleWhenOpen;
    return {
      src,
      sk,
      localBucketId,
      compiled,
      scoped,
      enabled,
      paused: collapsed && eligibleWhenOpen,
    };
  });

  const resetKey = JSON.stringify([
    scope,
    baseFilters,
    effectiveBoardSort,
    serializeMatchedWorkspaces(matchedWorkspaceIdsByComputer),
    labelView.include,
    labelView.exclude,
    labelView.withoutGroups,
    labelView.unlabeled,
    labelView.sortGroup,
    labelView.columnGroup,
    column.key,
    sourcePlans.map(plan => [
      plan.sk,
      plan.src.status,
      plan.src.revision,
      plan.scoped.emptyRemoteMatch,
      plan.scoped.filters,
    ]),
  ]);

  const [pagingState, setPagingState] = useState<BoardLabelPagingState>(() =>
    emptyBoardLabelPagingState(resetKey)
  );
  if (pagingState.resetKey !== resetKey) {
    setPagingState(emptyBoardLabelPagingState(resetKey));
  }
  const activePaging =
    pagingState.resetKey === resetKey ? pagingState : emptyBoardLabelPagingState(resetKey);
  const extraCursors = activePaging.cursors;
  const previousFailed = activePaging.failed;

  const rawSlots: Array<{
    sk: string;
    src: SessionLabelSourceCatalog;
    compiled: CompiledSourceLabelRead;
    workspaceMatched: boolean;
    localBucketId: string | null;
    filters: SessionListFilters;
    cursor: string | undefined;
    enabled: boolean;
    paused: boolean;
  }> = [];
  for (const plan of sourcePlans) {
    const base = {
      sk: plan.sk,
      src: plan.src,
      compiled: plan.compiled,
      workspaceMatched: plan.scoped.workspaceMatchState === "matched",
      localBucketId: plan.localBucketId,
      filters: plan.scoped.filters,
      enabled: plan.enabled,
      paused: plan.paused,
    };
    rawSlots.push({ ...base, cursor: undefined });
    if (!(plan.sk in previousFailed)) {
      for (const cursor of extraCursors[plan.sk] ?? []) {
        rawSlots.push({ ...base, cursor });
      }
    }
  }
  const slots = filterGatedBoardContinuationSlots(rawSlots, gateStore, slot => slot.src.computerId);

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.src.computerId),
      ...boardHeadGateQueryOptions(gateStore, slot.filters, slot.cursor, slot.src.computerId),
      enabled: slot.enabled,
    })),
  });

  const slotEntries = slots.map(slot => ({
    key: slot.sk,
    computerId: slot.src.computerId,
    cursor: slot.cursor,
    filters: slot.filters,
    active: slot.enabled,
    paused: slot.paused,
    offline: slot.src.status === "offline" && slot.workspaceMatched && scope !== null,
    labelConstrained: true,
  }));
  const paging = reconcileBoardPagingAndChains({
    slotEntries,
    queries: queries.map(query => ({
      data: query.data,
      isError: query.isError,
      isFetching: query.isFetching,
      error: query.error,
    })),
    previousFailed,
    previousCursors: extraCursors,
    gateStore,
  });
  if (paging.changed && pagingState.resetKey === resetKey) {
    setPagingState({
      resetKey,
      cursors: paging.cursors,
      failed: paging.localFailed,
    });
  }
  const { headEntries, effectiveFailed: activeFailed, restartingKeys, validCountByKey } = paging;

  useBoardLabelGatedHeadRecovery({
    queryClient,
    resetKey,
    gatedHeads: queryClient ? buildGatedBoardHeads(headEntries, activeFailed) : [],
    restartingHeads: queryClient ? buildGatedBoardHeads(headEntries, restartingKeys) : [],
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

  const rowsBySource = new Map<string, SessionPayload[]>();
  const offlineSourcesSeen = new Set<string>();
  const pagingBySource = new Map<string, { hasMore: boolean; nextCursor: string | null }>();
  const firstSlotBySource = new Map<string, { index: number; filters: SessionListFilters }>();
  const unavailableSources = new Set<string>();
  const deniedSources: Array<{ sk: string; name: string }> = [];
  const failedFirstSources: Array<{ sk: string; name: string }> = [];
  const failedMoreSources: Array<{ sk: string; name: string }> = [];
  const retryTargets: Array<{ sk: string; index: number; filters: SessionListFilters }> = [];
  let summedTotal = 0;
  let hasTotal = false;
  let isLoading = false;
  let isFetchingNextPage = false;

  const seenPageIndexBySource = new Map<string, number>();
  const validatedCursorsBySource = new Map<string, Set<string>>();
  slots.forEach((slot, index) => {
    if (!slot.cursor && !firstSlotBySource.has(slot.sk)) {
      firstSlotBySource.set(slot.sk, { index, filters: slot.filters });
    }
    const offlineEligible =
      slot.src.status === "offline" &&
      slot.src.revision !== "" &&
      !slot.compiled.impossible &&
      !slot.compiled.blockedByCatalog &&
      slot.workspaceMatched &&
      !slot.cursor &&
      !collapsed &&
      scope !== null &&
      !(slot.sk in activeFailed) &&
      !headStatusBySource?.get(slot.sk)?.error &&
      !isLabeledCatalogDeniedForOfflineFallback(queryClient, slot.filters, slot.src.computerId) &&
      (column.bucketId === null || slot.localBucketId !== null);
    if (offlineEligible) {
      const cached = readCachedOfflineThreadsForComputer(
        queryClient,
        slot.src.computerId,
        slot.filters,
        slot.src
      );
      const list = rowsBySource.get(slot.sk) ?? [];
      list.push(
        ...withSessionsComputer([...cached.sessions, ...cached.ancestors], slot.src.computerId)
      );
      rowsBySource.set(slot.sk, list);
      offlineSourcesSeen.add(slot.sk);
      pagingBySource.set(slot.sk, { hasMore: false, nextCursor: null });
      return;
    }
    const q = queries[index];
    if (!q || !slot.enabled) return;
    if (restartingKeys.has(slot.sk)) {
      isLoading = true;
      return;
    }
    if (slot.sk in activeFailed) {
      unavailableSources.add(slot.sk);
      return;
    }
    const pageIndex = seenPageIndexBySource.get(slot.sk) ?? 0;
    seenPageIndexBySource.set(slot.sk, pageIndex + 1);
    if (q.isLoading && !slot.cursor) isLoading = true;
    if (q.isFetching && slot.cursor) isFetchingNextPage = true;
    if (pageIndex >= (validCountByKey.get(slot.sk) ?? 0)) return;
    const page = q.data;
    if (!page || !isValidSessionCatalogPageLabelContract(slot.filters, page)) {
      return;
    }
    if (slot.cursor) {
      let validatedCursors = validatedCursorsBySource.get(slot.sk);
      if (!validatedCursors) {
        validatedCursors = new Set<string>();
        validatedCursorsBySource.set(slot.sk, validatedCursors);
      }
      validatedCursors.add(slot.cursor);
    }
    if (!slot.cursor && page.page.total != null) {
      hasTotal = true;
      summedTotal += page.page.total;
    }
    const list = rowsBySource.get(slot.sk) ?? [];
    list.push(
      ...withSessionsComputer([...page.sessions, ...(page.ancestors ?? [])], slot.src.computerId)
    );
    rowsBySource.set(slot.sk, list);
    const validatedCursors = validatedCursorsBySource.get(slot.sk);
    const rawNextCursor =
      page.page.has_more && page.page.next_cursor ? page.page.next_cursor : null;
    const nextCursor =
      rawNextCursor && !validatedCursors?.has(rawNextCursor) ? rawNextCursor : null;
    pagingBySource.set(slot.sk, { hasMore: nextCursor !== null, nextCursor });
  });

  for (const plan of sourcePlans) {
    if (plan.src.status !== "ok") {
      unavailableSources.add(plan.sk);
    }
    const failure = activeFailed[plan.sk];
    if (!failure) continue;
    unavailableSources.add(plan.sk);
    if (!plan.enabled && failure.kind !== "denied") continue;
    if (failure.kind === "denied") {
      deniedSources.push({ sk: plan.sk, name: plan.src.computerName });
      continue;
    }
    if (failure.page1WasFailed) {
      failedFirstSources.push({ sk: plan.sk, name: plan.src.computerName });
    } else {
      failedMoreSources.push({ sk: plan.sk, name: plan.src.computerName });
    }
    const headSlot = firstSlotBySource.get(plan.sk);
    if (headSlot) {
      retryTargets.push({ sk: plan.sk, index: headSlot.index, filters: headSlot.filters });
    }
  }

  const { mergeEntries, childrenByRoot, allFrontiersKnown } = buildBoardLabelColumnMergeEntries({
    sourcePlans,
    scope,
    collapsed,
    columnBucketId: column.bucketId,
    activeFailed,
    headStatusBySource,
    rowsBySource,
    pagingBySource,
    offlineSourcesSeen,
  });
  if (!allFrontiersKnown) isLoading = true;

  const { sessions: roots, nextTarget } = mergeBoardOrderedEntries({
    entries: mergeEntries,
    sortGroup: labelView.sortGroup,
    facets: sortContext.facets.length > 0 ? sortContext.facets : labelSources.facets,
    sortFacet: sortContext.sortFacet,
    boardSort,
  });
  const hasPendingDiscovery = sourcePlans.some(
    plan =>
      (plan.src.status === "ok" || plan.src.status === "loading") &&
      !plan.scoped.emptyRemoteMatch &&
      (plan.src.status === "loading" || plan.scoped.workspaceMatchState === "pending")
  );
  const totalCount =
    !hasPendingDiscovery && (allFrontiersKnown || column.count !== undefined)
      ? resolveBoardLabelColumnPaneTotalCount({
          columnBucketId: column.bucketId,
          columnCount: column.count,
          plans: sourcePlans.map(plan => ({
            sk: plan.sk,
            srcStatus: plan.src.status,
            emptyRemoteMatch: plan.scoped.emptyRemoteMatch,
            impossible: plan.compiled.impossible,
            localBucketId: plan.localBucketId,
          })),
          unavailableSources,
          activeFailed,
          pagingBySource,
          headStatusBySource,
          hasTotal,
          summedTotal,
        })
      : undefined;
  const isError =
    deniedSources.length > 0 || failedFirstSources.length > 0 || failedMoreSources.length > 0;
  const canRetry = retryTargets.length > 0;
  const retryFailed = () => {
    if (retryTargets.length === 0) return;
    const capturedResetKey = resetKey;
    for (const target of retryTargets) {
      const slot = slots[target.index];
      const headQuery = queries[target.index];
      if (!slot?.enabled || !headQuery) continue;
      retryGatedBoardLabelHead({
        gateStore,
        computerId: slot.src.computerId,
        key: target.sk,
        filters: target.filters,
        capturedResetKey,
        refetch: () => headQuery.refetch(),
        setPagingState,
      });
    }
  };
  const fetchNextPage = () => {
    if (isFetchingNextPage || !nextTarget || nextTarget.specKey in activeFailed) return;
    const targetSk = nextTarget.specKey;
    const targetCursor = nextTarget.cursor;
    setPagingState(prev => {
      const base = prev.resetKey === resetKey ? prev : emptyBoardLabelPagingState(resetKey);
      if (targetSk in base.failed) return base;
      const existing = base.cursors[targetSk] ?? [];
      if (existing.includes(targetCursor)) return base;
      return {
        ...base,
        cursors: { ...base.cursors, [targetSk]: [...existing, targetCursor] },
      };
    });
  };

  return {
    roots,
    childrenByRoot,
    totalCount,
    isLoading,
    isError,
    canRetry,
    deniedSources,
    failedFirstSources,
    failedMoreSources,
    isFetchingNextPage,
    nextTarget,
    retryFailed,
    fetchNextPage,
  };
}
