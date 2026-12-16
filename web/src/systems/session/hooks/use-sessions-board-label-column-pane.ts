import { useContext, useState } from "react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionBoardLabelColumnIdentity } from "../lib/session-board-label-columns";
import {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  groupBoardColumnThreadRows,
  isHeadConfirmedZeroBucket,
  mergeBoardOrderedEntries,
  reconcileBoardLabelPagingFailures,
  scopeLabelBoardFilters,
  serializeMatchedWorkspaces,
  type BoardLabelPagingState,
  type BoardMergeSourceEntry,
  type HeadBucketStatus,
} from "../lib/session-board-label-query";
import { isValidSessionCatalogPageLabelContract } from "../lib/session-catalog-label-contract";
import {
  SESSION_BOARD_PAGE_SIZE,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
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
  const sources =
    activeSources && activeSources.length > 0
      ? activeSources
      : sourceCatalog
        ? [sourceCatalog]
        : [];
  const useCommonSort = sources.length > 1;
  const effectiveBoardSort = sessionBoardSort(boardSort);
  const sourcePlans = sources.map(src => {
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    const localBucketId = column.bucketId === null ? null : (column.sourceLabelId.get(sk) ?? null);
    const compiled = compileLabelReadForSource({
      view: labelView,
      facets: labelSources.facets,
      source: src,
      mode: "board",
      useCommonSortOrder: useCommonSort,
      bucketId: localBucketId,
    });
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
    const enabled =
      !collapsed &&
      scope !== null &&
      src.status === "ok" &&
      !compiled.impossible &&
      !compiled.blockedByCatalog &&
      !scoped.emptyRemoteMatch &&
      (column.bucketId === null || localBucketId !== null) &&
      !headConfirmedZero &&
      !waitingForHead &&
      !head?.error;
    return { src, sk, localBucketId, compiled, scoped, enabled };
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

  const slots: Array<{
    sk: string;
    src: SessionLabelSourceCatalog;
    compiled: CompiledSourceLabelRead;
    emptyRemoteMatch: boolean;
    localBucketId: string | null;
    filters: SessionListFilters;
    cursor: string | undefined;
    enabled: boolean;
  }> = [];
  for (const plan of sourcePlans) {
    slots.push({
      sk: plan.sk,
      src: plan.src,
      compiled: plan.compiled,
      emptyRemoteMatch: plan.scoped.emptyRemoteMatch,
      localBucketId: plan.localBucketId,
      filters: plan.scoped.filters,
      cursor: undefined,
      enabled: plan.enabled,
    });
    if (!(plan.sk in previousFailed)) {
      for (const cursor of extraCursors[plan.sk] ?? []) {
        slots.push({
          sk: plan.sk,
          src: plan.src,
          compiled: plan.compiled,
          emptyRemoteMatch: plan.scoped.emptyRemoteMatch,
          localBucketId: plan.localBucketId,
          filters: plan.scoped.filters,
          cursor,
          enabled: plan.enabled,
        });
      }
    }
  }

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.src.computerId),
      enabled: slot.enabled,
    })),
  });

  const reconciled = reconcileBoardLabelPagingFailures({
    slots: slots.map(slot => ({
      key: slot.sk,
      cursor: slot.cursor,
      filters: slot.filters,
      active: slot.enabled,
      labelConstrained: true,
    })),
    queries: queries.map(query => ({
      data: query.data,
      isError: query.isError,
      isFetching: query.isFetching,
      error: query.error,
    })),
    previousFailed,
    previousCursors: extraCursors,
  });
  if (reconciled.changed && pagingState.resetKey === resetKey) {
    setPagingState({
      resetKey,
      cursors: reconciled.cursors,
      failed: reconciled.failed,
    });
  }
  const activeFailed = reconciled.failed;

  const rowsBySource = new Map<string, SessionPayload[]>();
  const offlineSourcesSeen = new Set<string>();
  const pagingBySource = new Map<string, { hasMore: boolean; nextCursor: string | null }>();
  const firstSlotBySource = new Map<string, { index: number; filters: SessionListFilters }>();
  const localBucketBySource = new Map<string, string | null>();
  const unavailableSources = new Set<string>();
  const deniedSources: Array<{ sk: string; name: string }> = [];
  const failedFirstSources: Array<{ sk: string; name: string }> = [];
  const failedMoreSources: Array<{ sk: string; name: string }> = [];
  const retryTargets: Array<{ sk: string; index: number; filters: SessionListFilters }> = [];
  let summedTotal = 0;
  let hasTotal = false;
  let isLoading = false;
  let isFetchingNextPage = false;

  slots.forEach((slot, index) => {
    if (!slot.cursor && !firstSlotBySource.has(slot.sk)) {
      firstSlotBySource.set(slot.sk, { index, filters: slot.filters });
      localBucketBySource.set(slot.sk, slot.localBucketId);
    }
    const offlineEligible =
      slot.src.status === "offline" &&
      slot.src.revision !== "" &&
      !slot.compiled.impossible &&
      !slot.compiled.blockedByCatalog &&
      !slot.emptyRemoteMatch &&
      !slot.cursor &&
      !collapsed &&
      scope !== null &&
      (column.bucketId === null || slot.localBucketId !== null);
    if (offlineEligible) {
      const cached = readCachedOfflineThreadsForComputer(
        queryClient,
        slot.src.computerId,
        slot.filters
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
    if (slot.sk in activeFailed) {
      unavailableSources.add(slot.sk);
      return;
    }
    if (q.isLoading && !slot.cursor) isLoading = true;
    if (q.isFetching && slot.cursor) isFetchingNextPage = true;
    const page = q.data;
    if (!page || !isValidSessionCatalogPageLabelContract(slot.filters, page)) {
      return;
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
    const seen = reconciled.cursors[slot.sk] ?? [];
    const nextCursor =
      page.page.has_more && page.page.next_cursor && !seen.includes(page.page.next_cursor)
        ? page.page.next_cursor
        : null;
    pagingBySource.set(slot.sk, { hasMore: nextCursor !== null, nextCursor });
  });

  for (const plan of sourcePlans) {
    const failure = activeFailed[plan.sk];
    if (!failure || !plan.enabled) continue;
    unavailableSources.add(plan.sk);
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

  const childrenByRoot = new Map<string, SessionPayload[]>();
  const mergeEntries: BoardMergeSourceEntry[] = [];
  for (const src of sources) {
    const sk = sourceCatalogKey(src.computerId, src.profileId);
    const raw = rowsBySource.get(sk);
    const paging = pagingBySource.get(sk);
    if (!raw && !paging) continue;
    const grouped = groupBoardColumnThreadRows(raw ?? [], offlineSourcesSeen.has(sk));
    for (const [rootKey, children] of grouped.childrenByRoot) {
      const existing = childrenByRoot.get(rootKey) ?? [];
      for (const child of children) {
        if (!existing.some(item => item.id === child.id)) existing.push(child);
      }
      childrenByRoot.set(rootKey, existing);
    }
    mergeEntries.push({
      specKey: sk,
      computerId: src.computerId,
      profileId: src.profileId,
      sessions: grouped.roots,
      hasMore: paging?.hasMore ?? false,
      nextCursor: paging?.nextCursor ?? null,
    });
  }

  const { sessions: roots, nextTarget } = mergeBoardOrderedEntries({
    entries: mergeEntries,
    sortGroup: labelView.sortGroup,
    facets: labelSources.facets,
    boardSort,
  });
  let unavailableHeadCount = 0;
  for (const sk of unavailableSources) {
    const head = headStatusBySource?.get(sk);
    if (!head || head.error) continue;
    if (head.missingAxis) {
      if (column.bucketId === null) unavailableHeadCount += head.missingAxisTotal ?? 0;
    } else if (head.buckets) {
      const targetId = column.bucketId === null ? null : (localBucketBySource.get(sk) ?? null);
      const entry = head.buckets.find(bucket => bucket.label_id === targetId);
      unavailableHeadCount += entry?.total ?? 0;
    }
  }
  const adjustedColumnCount =
    column.count !== undefined ? Math.max(0, column.count - unavailableHeadCount) : undefined;
  const totalCount: number | undefined =
    adjustedColumnCount !== undefined ? adjustedColumnCount : hasTotal ? summedTotal : undefined;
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
      void headQuery.refetch().then(result => {
        setPagingState(prev =>
          applyBoardLabelRetryResult({
            prev,
            capturedResetKey,
            key: target.sk,
            filters: target.filters,
            result,
          })
        );
      });
    }
  };
  const fetchNextPage = () => {
    if (!nextTarget) return;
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
