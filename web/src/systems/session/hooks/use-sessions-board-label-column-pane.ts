import { useContext, useState } from "react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionBoardLabelColumnIdentity } from "../lib/session-board-label-columns";
import {
  groupBoardColumnThreadRows,
  isBoardForbiddenError,
  isHeadConfirmedZeroBucket,
  isValidBoardLabelProjectionPage,
  mergeBoardOrderedEntries,
  scopeLabelBoardFilters,
  type BoardMergeSourceEntry,
  type HeadBucketStatus,
} from "../lib/session-board-label-query";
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
import type { SessionListSort } from "../lib/session-list-preferences";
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
    together = false,
  } = props;
  const queryClient = useContext(QueryClientContext);
  const sources =
    activeSources && activeSources.length > 0
      ? activeSources
      : sourceCatalog
        ? [sourceCatalog]
        : [];
  const useCommonSort = together && sources.length > 1;
  const resetKey = JSON.stringify([
    scope,
    baseFilters,
    labelView.include,
    labelView.exclude,
    labelView.withoutGroups,
    labelView.unlabeled,
    labelView.sortGroup,
    labelView.columnGroup,
    column.key,
    sources.map(src => `${src.computerId}:${src.profileId}:${src.revision}:${src.status}`),
  ]);
  const [cursorState, setCursorState] = useState<{
    resetKey: string;
    bySource: Record<string, string[]>;
  }>({ resetKey: "", bySource: {} });
  const extraCursors = cursorState.resetKey === resetKey ? cursorState.bySource : {};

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
  for (const src of sources) {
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
    slots.push({
      sk,
      src,
      compiled,
      emptyRemoteMatch: scoped.emptyRemoteMatch,
      localBucketId,
      filters: scoped.filters,
      cursor: undefined,
      enabled,
    });
    for (const cursor of extraCursors[sk] ?? []) {
      slots.push({
        sk,
        src,
        compiled,
        emptyRemoteMatch: scoped.emptyRemoteMatch,
        localBucketId,
        filters: scoped.filters,
        cursor,
        enabled,
      });
    }
  }

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.src.computerId),
      enabled: slot.enabled,
    })),
  });

  const rowsBySource = new Map<string, SessionPayload[]>();
  const offlineSourcesSeen = new Set<string>();
  const pagingBySource = new Map<string, { hasMore: boolean; nextCursor: string | null }>();
  const firstSlotIndexBySource = new Map<string, number>();
  const localBucketBySource = new Map<string, string | null>();
  const haltedSources = new Set<string>();
  const unavailableSources = new Set<string>();
  const deniedSources: Array<{ sk: string; name: string }> = [];
  const failedFirstSources: Array<{ sk: string; name: string }> = [];
  const failedMoreSources: Array<{ sk: string; name: string }> = [];
  const retryableQuerySet = new Set<number>();
  const resetOnRetrySourceKeys = new Set<string>();
  let summedTotal = 0;
  let hasTotal = false;
  let isLoading = false;
  let isFetchingNextPage = false;

  slots.forEach((slot, index) => {
    if (!slot.cursor && !firstSlotIndexBySource.has(slot.sk)) {
      firstSlotIndexBySource.set(slot.sk, index);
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
    if (!q || !slot.enabled || haltedSources.has(slot.sk)) return;
    if (q.isLoading && !slot.cursor) isLoading = true;
    if (q.isFetching && slot.cursor) isFetchingNextPage = true;

    const projectionValid =
      !q.isError &&
      q.data !== undefined &&
      isValidBoardLabelProjectionPage(q.data, {
        requestedThreads: true,
        requestedLabelSort: Boolean(slot.compiled.params.label_sort_group),
        expectedCatalogRevision: slot.compiled.params.label_catalog_revision ?? slot.src.revision,
      });

    if (q.isError || (q.data !== undefined && !projectionValid)) {
      haltedSources.add(slot.sk);
      unavailableSources.add(slot.sk);
      rowsBySource.delete(slot.sk);
      pagingBySource.delete(slot.sk);
      const denied = q.isError && isBoardForbiddenError(q.error);
      if (denied) {
        deniedSources.push({ sk: slot.sk, name: slot.src.computerName });
        return;
      }
      if (!slot.cursor) {
        failedFirstSources.push({ sk: slot.sk, name: slot.src.computerName });
      } else {
        failedMoreSources.push({ sk: slot.sk, name: slot.src.computerName });
      }
      retryableQuerySet.add(firstSlotIndexBySource.get(slot.sk) ?? index);
      resetOnRetrySourceKeys.add(slot.sk);
      return;
    }

    const page = q.data;
    if (!page) return;
    if (!slot.cursor && page.page.total != null) {
      hasTotal = true;
      summedTotal += page.page.total;
    }
    const list = rowsBySource.get(slot.sk) ?? [];
    list.push(
      ...withSessionsComputer([...page.sessions, ...(page.ancestors ?? [])], slot.src.computerId)
    );
    rowsBySource.set(slot.sk, list);
    const seen = extraCursors[slot.sk] ?? [];
    const nextCursor =
      page.page.has_more && page.page.next_cursor && !seen.includes(page.page.next_cursor)
        ? page.page.next_cursor
        : null;
    pagingBySource.set(slot.sk, { hasMore: nextCursor !== null, nextCursor });
  });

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
  const totalCount = adjustedColumnCount ?? (hasTotal ? summedTotal : roots.length);
  const retryableQueryIndices = [...retryableQuerySet];
  const isError =
    deniedSources.length > 0 || failedFirstSources.length > 0 || failedMoreSources.length > 0;
  const canRetry = retryableQueryIndices.length > 0;
  const retryFailed = () => {
    if (retryableQueryIndices.length === 0) return;
    if (resetOnRetrySourceKeys.size > 0) {
      setCursorState(prev => {
        if (prev.resetKey !== resetKey) return prev;
        const nextBySource = { ...prev.bySource };
        let changed = false;
        for (const sk of resetOnRetrySourceKeys) {
          if (sk in nextBySource) {
            delete nextBySource[sk];
            changed = true;
          }
        }
        return changed ? { resetKey, bySource: nextBySource } : prev;
      });
    }
    for (const idx of retryableQueryIndices) {
      const slot = slots[idx];
      if (slot?.enabled) void queries[idx]?.refetch();
    }
  };
  const fetchNextPage = () => {
    if (!nextTarget) return;
    const targetSk = nextTarget.specKey;
    const targetCursor = nextTarget.cursor;
    setCursorState(prev => {
      const base = prev.resetKey === resetKey ? prev.bySource : {};
      const existing = base[targetSk] ?? [];
      if (existing.includes(targetCursor)) return prev;
      return {
        resetKey,
        bySource: { ...base, [targetSk]: [...existing, targetCursor] },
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
