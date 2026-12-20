import { type Locale, getLocale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { SessionBoardLabelColumnIdentity } from "./session-board-label-columns";
import {
  emptyBoardLabelPagingState,
  isHeadConfirmedZeroBucket,
  mergeBoardOrderedEntries,
  resolveBoardLabelColumnPaneTotalCount,
  scopeLabelBoardFilters,
  serializeMatchedWorkspaces,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
  type HeadBucketStatus,
} from "./session-board-label-query";
import { retryGatedBoardLabelHead } from "./session-board-label-retry";
import { buildBoardLabelColumnMergeEntries } from "./session-board-frontier";
import { resolveBoardLabelSortContextForCatalogs } from "./session-board-multi-specs";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { SESSION_BOARD_PAGE_SIZE } from "./session-catalog-options";
import {
  isLabeledCatalogDeniedForOfflineFallback,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import { sourceCatalogKey } from "./session-labels-model";
import {
  compileLabelReadForSource,
  projectSortOrderForSource,
  type CompiledSourceLabelRead,
} from "./session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import { sessionBoardSort, type SessionListSort } from "./session-list-preferences";
import { readCachedOfflineThreadsForComputer } from "./session-offline-catalog";
import { withSessionsComputer } from "./session-row-ref";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

export interface BoardColumnSourcePlan {
  src: SessionLabelSourceCatalog;
  sk: string;
  localBucketId: string | null;
  compiled: CompiledSourceLabelRead;
  scoped: ReturnType<typeof scopeLabelBoardFilters>;
  enabled: boolean;
  paused: boolean;
}

export interface BoardColumnRawSlot {
  sk: string;
  src: SessionLabelSourceCatalog;
  compiled: CompiledSourceLabelRead;
  workspaceMatched: boolean;
  localBucketId: string | null;
  filters: SessionListFilters;
  cursor: string | undefined;
  enabled: boolean;
  paused: boolean;
}

export interface BoardColumnQueryResult {
  data: SessionCatalogPageResponse | undefined;
  isLoading: boolean;
  isFetching: boolean;
  isError: boolean;
  error: unknown;
  refetch: () => Promise<{ isError: boolean; data?: SessionCatalogPageResponse; error?: unknown }>;
}

export function buildBoardColumnSourcePlans(input: {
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
  boardSort: SessionListSort;
}) {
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
    boardSort,
  } = input;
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
  const sourcePlans: BoardColumnSourcePlan[] = sources.map(src => {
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
    return {
      src,
      sk,
      localBucketId,
      compiled,
      scoped,
      enabled: !collapsed && eligibleWhenOpen,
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

  return { sortContext, sourcePlans, resetKey };
}

export function buildBoardColumnRawSlots(
  sourcePlans: readonly BoardColumnSourcePlan[],
  previousFailed: Readonly<Record<string, BoardSpecFailureState>>,
  extraCursors: Readonly<Record<string, readonly string[]>>
): BoardColumnRawSlot[] {
  const rawSlots: BoardColumnRawSlot[] = [];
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
  return rawSlots;
}

export function buildBoardColumnSlotEntries(
  slots: readonly BoardColumnRawSlot[],
  scope: DataScope | null
) {
  return slots.map(slot => ({
    key: slot.sk,
    computerId: slot.src.computerId,
    cursor: slot.cursor,
    filters: slot.filters,
    active: slot.enabled,
    paused: slot.paused,
    offline: slot.src.status === "offline" && slot.workspaceMatched && scope !== null,
    labelConstrained: true,
  }));
}

export function aggregateBoardColumnPaneSlots(
  input: {
    column: SessionBoardLabelColumnIdentity;
    collapsed: boolean;
    scope: DataScope | null;
    queryClient: QueryClient | undefined;
    sourcePlans: readonly BoardColumnSourcePlan[];
    slots: readonly BoardColumnRawSlot[];
    queries: readonly BoardColumnQueryResult[];
    activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
    restartingKeys: ReadonlySet<string>;
    validCountByKey: ReadonlyMap<string, number>;
    headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
    sortContext: ReturnType<typeof resolveBoardLabelSortContextForCatalogs>;
    labelView: SessionLabelViewState;
    labelSources: SessionLabelSourcesModel;
    boardSort: SessionListSort;
  },
  locale: Locale = getLocale()
) {
  const {
    column,
    collapsed,
    scope,
    queryClient,
    sourcePlans,
    slots,
    queries,
    activeFailed,
    restartingKeys,
    validCountByKey,
    headStatusBySource,
    sortContext,
    labelView,
    labelSources,
    boardSort,
  } = input;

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
    if (!q || (!slot.enabled && !slot.paused)) return;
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
    if (!page || !isValidSessionCatalogPageLabelContract(slot.filters, page, undefined, locale))
      return;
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

  const { sessions: roots, nextTarget } = mergeBoardOrderedEntries(
    {
      entries: mergeEntries,
      sortGroup: labelView.sortGroup,
      facets: sortContext.facets.length > 0 ? sortContext.facets : labelSources.facets,
      sortFacet: sortContext.sortFacet,
      boardSort,
    },
    locale
  );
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

  return {
    roots,
    childrenByRoot,
    totalCount,
    isLoading,
    isError,
    canRetry: retryTargets.length > 0,
    deniedSources,
    failedFirstSources,
    failedMoreSources,
    isFetchingNextPage,
    nextTarget,
    retryTargets,
  };
}

export function retryBoardColumnFailedTargets(
  input: {
    retryTargets: ReadonlyArray<{ sk: string; index: number; filters: SessionListFilters }>;
    slots: readonly BoardColumnRawSlot[];
    queries: readonly BoardColumnQueryResult[];
    gateStore: LabeledCatalogGateStore | null;
    capturedResetKey: string;
    setPagingState: (updater: (prev: BoardLabelPagingState) => BoardLabelPagingState) => void;
  },
  locale: Locale = getLocale()
) {
  const { retryTargets, slots, queries, gateStore, capturedResetKey, setPagingState } = input;
  if (retryTargets.length === 0) return;
  for (const target of retryTargets) {
    const slot = slots[target.index];
    const headQuery = queries[target.index];
    if (!slot?.enabled || !headQuery) continue;
    retryGatedBoardLabelHead(
      {
        gateStore,
        computerId: slot.src.computerId,
        key: target.sk,
        filters: target.filters,
        capturedResetKey,
        refetch: () => headQuery.refetch(),
        setPagingState,
      },
      locale
    );
  }
}

export function appendBoardColumnCursor(
  prev: BoardLabelPagingState,
  resetKey: string,
  targetSk: string,
  targetCursor: string
): BoardLabelPagingState {
  const base = prev.resetKey === resetKey ? prev : emptyBoardLabelPagingState(resetKey);
  if (targetSk in base.failed) return base;
  const existing = base.cursors[targetSk] ?? [];
  if (existing.includes(targetCursor)) return base;
  return {
    ...base,
    cursors: { ...base.cursors, [targetSk]: [...existing, targetCursor] },
  };
}
