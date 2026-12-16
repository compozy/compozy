import { readCachedOfflineRowsForComputer } from "../lib/session-offline-catalog";
import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  SESSION_BOARD_COLUMNS,
  type SessionBoardColumnId,
  type SessionBoardPayload,
} from "../lib/session-board-contract";
import {
  applyBoardLabelRetryResult,
  collectLabelSortedBoardEntries,
  emptyBoardLabelPagingState,
  isLabelConstrainedBoardFilters,
  mergeBoardOrderedEntries,
  reconcileBoardLabelPagingFailures,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
} from "../lib/session-board-label-query";
import {
  countParticipatingBoardLabelSources,
  hasBoardLabelConstraints,
  recordBoardColumnProvenance,
  resolveScopedBoardTotal,
  type BoardStatusLaneBucket,
} from "../lib/session-board-multi-summary";

export type { BoardStatusLaneBucket };
import {
  SESSION_BOARD_PAGE_SIZE,
  SESSION_BOARD_REFETCH_MS,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import type { SessionListSort } from "../lib/session-list-preferences";
import { mergeTogetherFlatRows, type TogetherFlatPageEntry } from "../lib/session-list-together";
import type { LabelSourcesLookup } from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListFilters } from "../types";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionsBoardColumnView } from "./use-sessions-board";
import {
  appendMultiCursor,
  boardFilterSpecsForSource,
  resolveMultiBoardFailure,
  summarizeMultiQuerySlots,
  type MultiPageSlot,
  type MultiQuerySlotResult,
} from "./use-sessions-board-multi-pages";

interface ColumnSlot extends MultiPageSlot {
  columnId: SessionBoardColumnId;
}

function buildTogetherColumnView(input: {
  column: { id: SessionBoardColumnId; label: string };
  allSources: readonly ComputerSessionsSource[];
  answered: readonly ComputerSessionsSource[];
  localLens: ProfileScopeParams;
  slots: readonly ColumnSlot[];
  queries: readonly MultiQuerySlotResult[];
  queryClient: QueryClient | undefined;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
  bucket?: BoardStatusLaneBucket;
  onLoadMore: (columnId: SessionBoardColumnId, targetKey: string, cursor: string) => void;
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
  onRetryLabelSpec: (
    bucketKey: string,
    filters: SessionListFilters,
    query: MultiQuerySlotResult
  ) => void;
  computerBySessionId: Map<string, SessionRowComputerInfo>;
}): SessionsBoardColumnView {
  const {
    column,
    allSources,
    answered,
    localLens,
    slots,
    queries,
    queryClient,
    sort,
    labelView,
    labelSources,
    bucket,
    onLoadMore,
    activeFailed,
    onRetryLabelSpec,
    computerBySessionId,
  } = input;
  const colSlots: ColumnSlot[] = [];
  const colQueries: MultiQuerySlotResult[] = [];
  const firstSlotsByComputer = new Map<ComputerId, ColumnSlot>();
  const firstSlotsBySpec = new Map<string, ColumnSlot>();
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    if (slot.columnId !== column.id || slot.emptyRemoteMatch) continue;
    colSlots.push(slot);
    if (!firstSlotsByComputer.has(slot.source.key)) firstSlotsByComputer.set(slot.source.key, slot);
    const specKey = slot.specKey ?? slot.source.key;
    if (!slot.cursor && !firstSlotsBySpec.has(specKey)) firstSlotsBySpec.set(specKey, slot);
    if (queries[index]) colQueries.push(queries[index]!);
  }
  const colFailed: Record<string, BoardSpecFailureState> = {};
  const prefix = `${column.id}:`;
  for (const [key, value] of Object.entries(activeFailed)) {
    if (key.startsWith(prefix)) colFailed[key.slice(prefix.length)] = value;
  }
  const summary = summarizeMultiQuerySlots(colSlots, colQueries, colFailed);

  let count = 0;
  let hasCount = false;
  const labelConstrained = hasBoardLabelConstraints(labelView, bucket);
  const entries: TogetherFlatPageEntry[] = [];
  if (labelConstrained) {
    const resolvedTotals = resolveScopedBoardTotal({
      summary,
      allSources,
      slots: colSlots,
      localLens,
      labelSources,
    });
    count = resolvedTotals.total;
    hasCount = resolvedTotals.hasTotal;
    for (const [specKey, slot] of firstSlotsBySpec) {
      const source = slot.source;
      if (source.read === "offline") {
        const cached =
          slot.catalogRevision !== ""
            ? readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters)
            : [];
        entries.push({
          sourceKey: specKey,
          profileId: slot.profileId,
          source,
          sessions: cached,
          hasMore: false,
          nextCursor: null,
        });
        continue;
      }
      const bucketRows = summary.sessionsBySpec.get(specKey) ?? [];
      const last = summary.lastPageBySpec.get(specKey);
      entries.push({
        sourceKey: specKey,
        profileId: slot.profileId,
        source,
        sessions: bucketRows,
        hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
        nextCursor: last?.page.next_cursor ?? null,
      });
    }
  } else {
    for (const source of answered) {
      const slot = firstSlotsByComputer.get(source.key);
      if (!slot) continue;
      const facetCount = source.facets?.facets.board?.[column.id];
      if (facetCount !== undefined) {
        hasCount = true;
        count += facetCount;
      }
      if (source.read === "offline") {
        const cached =
          slot.catalogRevision !== ""
            ? readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters)
            : [];
        entries.push({ source, sessions: cached, hasMore: false, nextCursor: null });
        continue;
      }
      const bucket = summary.sessionsBySource.get(source.key) ?? [];
      const last = summary.lastPageBySource.get(source.key);
      entries.push({
        source,
        sessions: bucket,
        hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
        nextCursor: last?.page.next_cursor ?? null,
      });
    }
  }

  recordBoardColumnProvenance(entries, computerBySessionId);
  const labelSorted =
    labelView?.sortGroup !== null &&
    labelView?.sortGroup !== undefined &&
    labelSources !== undefined;
  let sessions: SessionBoardPayload[];
  let nextKey: string | null;
  let nextCursor: string | null;
  if (labelSorted) {
    const merged = mergeBoardOrderedEntries({
      entries: collectLabelSortedBoardEntries({
        slots: colSlots,
        sessionsBySpec: summary.sessionsBySpec,
        lastPageBySpec: summary.lastPageBySpec,
        queryClient,
      }),
      sortGroup: labelView.sortGroup,
      facets: labelSources.facets,
      boardSort: sort,
    });
    sessions = merged.sessions;
    nextKey = merged.nextTarget?.specKey ?? null;
    nextCursor = merged.nextTarget?.cursor ?? null;
  } else {
    const { rows, next } = mergeTogetherFlatRows(entries, sort);
    sessions = rows.map(row => row.session as SessionBoardPayload);
    nextKey = next?.sourceKey ?? next?.computerId ?? null;
    nextCursor = next?.nextCursor ?? null;
  }
  const failure = resolveMultiBoardFailure(summary, sessions.length);

  return {
    id: column.id,
    label: column.label,
    sessions,
    loading: summary.initialLoading && sessions.length === 0,
    failure,
    retrying: failure !== null && summary.fetching,
    fetching: summary.fetching,
    hasMore: nextKey !== null && nextCursor !== null,
    loadingMore: summary.loadingMore,
    loadMore: () => {
      if (!nextKey || !nextCursor || summary.loadingMore) return;
      onLoadMore(column.id, nextKey, nextCursor);
    },
    retry: () => {
      for (const idx of summary.retryableSlotIndices) {
        const slot = colSlots[idx];
        const query = colQueries[idx];
        if (!slot || slot.source.read !== "ok" || slot.emptyRemoteMatch || !query) continue;
        const specKey = slot.specKey ?? slot.source.key;
        const bucketKey = `${column.id}:${specKey}`;
        if (bucketKey in activeFailed) {
          onRetryLabelSpec(bucketKey, slot.filters, query);
        } else {
          void query.refetch();
        }
      }
    },
    total: hasCount ? count : undefined,
    count: hasCount ? count : undefined,
  };
}

/**
 * Together + None Kanban columns (`Opus 4`, `Astra 9`): merges per-computer column pages
 * ordered by window sort, sums `facets.board`, and tracks qualified computer provenance.
 */
export function useTogetherBoardColumns(options: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  sort: SessionListSort;
  enabled: boolean;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
  bucket?: BoardStatusLaneBucket;
}): {
  columns: SessionsBoardColumnView[] | null;
  computerBySessionId: Map<string, SessionRowComputerInfo>;
  failedSpecs: ReadonlySet<string>;
  deniedSpecs: ReadonlySet<string>;
} {
  const { sources, scope, shared, localLens, sort, enabled, labelView, labelSources, bucket } =
    options;
  const queryClient = useContext(QueryClientContext);
  const answered =
    enabled && scope !== null
      ? sources.filter(source => source.read === "ok" || source.read === "offline")
      : [];
  const resetKey = JSON.stringify([
    scope,
    shared,
    localLens,
    labelView,
    bucket ? [bucket.key, bucket.isMissing, [...bucket.labelIdBySource.entries()]] : null,
    answered.map(s => [s.key, s.read, s.matchedWorkspaceIds]),
    labelSources?.sources.map(
      src => `${src.computerId}:${src.profileId}:${src.revision}:${src.status}`
    ),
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

  const labelConstrained = hasBoardLabelConstraints(labelView, bucket);
  const useCommonSortOrder =
    countParticipatingBoardLabelSources(answered, localLens, labelSources) > 1;
  const slots: ColumnSlot[] = [];
  for (const column of SESSION_BOARD_COLUMNS) {
    for (let index = 0; index < answered.length; index++) {
      const source = answered[index]!;
      const specs = boardFilterSpecsForSource(
        source,
        scope,
        shared,
        localLens,
        labelView,
        labelSources,
        useCommonSortOrder,
        bucket
      );
      for (const spec of specs) {
        const filters: SessionListFilters = {
          ...spec.filters,
          board_column: [column.id],
          limit: SESSION_BOARD_PAGE_SIZE,
          skip_total: labelConstrained ? false : true,
        };
        const cursorKey = spec.specKey ?? source.key;
        const bucketKey = `${column.id}:${cursorKey}`;
        slots.push({
          columnId: column.id,
          specKey: cursorKey,
          profileId: spec.profileId,
          catalogRevision: spec.catalogRevision,
          source,
          sourceIndex: index,
          filters,
          emptyRemoteMatch: spec.emptyRemoteMatch,
          cursor: undefined,
        });
        if (!(bucketKey in activePaging.failed)) {
          for (const cursor of activeCursors[bucketKey] ?? []) {
            slots.push({
              columnId: column.id,
              specKey: cursorKey,
              profileId: spec.profileId,
              catalogRevision: spec.catalogRevision,
              source,
              sourceIndex: index,
              filters: { ...filters, skip_total: true },
              emptyRemoteMatch: spec.emptyRemoteMatch,
              cursor,
            });
          }
        }
      }
    }
  }

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(slot.source.isLocal ? { refetchInterval: SESSION_BOARD_REFETCH_MS } : {}),
      enabled: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
    })),
  });

  const reconciled = reconcileBoardLabelPagingFailures({
    slots: slots.map(slot => ({
      key: `${slot.columnId}:${slot.specKey ?? slot.source.key}`,
      cursor: slot.cursor,
      filters: slot.filters,
      active: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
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
  });
  if (reconciled.changed && pagingState.resetKey === resetKey) {
    setPagingState({ resetKey, cursors: reconciled.cursors, failed: reconciled.failed });
  }

  const computerBySessionId = new Map<string, SessionRowComputerInfo>();
  const failedSpecs = new Set<string>();
  const deniedSpecs = new Set<string>();
  for (const [bucketKey, state] of Object.entries(reconciled.failed)) {
    const colon = bucketKey.indexOf(":");
    const specKey = colon >= 0 ? bucketKey.slice(colon + 1) : bucketKey;
    if (state.kind === "denied") deniedSpecs.add(specKey);
    else failedSpecs.add(specKey);
  }
  if (!enabled) return { columns: null, computerBySessionId, failedSpecs, deniedSpecs };

  const onLoadMore = (columnId: SessionBoardColumnId, targetKey: string, cursor: string) => {
    const bucketKey = `${columnId}:${targetKey}`;
    setPagingState(prev => {
      const base = prev.resetKey === resetKey ? prev : emptyBoardLabelPagingState(resetKey);
      if (bucketKey in base.failed) return base;
      const next = appendMultiCursor(base, resetKey, bucketKey, cursor);
      return { ...base, cursors: next.cursors };
    });
  };
  const onRetryLabelSpec = (
    bucketKey: string,
    filters: SessionListFilters,
    query: MultiQuerySlotResult
  ) => {
    const capturedResetKey = resetKey;
    void query.refetch().then(result => {
      setPagingState(prev =>
        applyBoardLabelRetryResult({
          prev,
          capturedResetKey,
          key: bucketKey,
          filters,
          result,
        })
      );
    });
  };
  const columns = SESSION_BOARD_COLUMNS.map(column =>
    buildTogetherColumnView({
      column,
      allSources: sources,
      answered,
      localLens,
      slots,
      queries,
      queryClient,
      sort,
      labelView,
      labelSources,
      bucket,
      onLoadMore,
      activeFailed: reconciled.failed,
      onRetryLabelSpec,
      computerBySessionId,
    })
  );
  return { columns, computerBySessionId, failedSpecs, deniedSpecs };
}

/**
 * Per-lane Status reader for Kanban horizontal label swimlanes (`_uiux.md` §F):
 * reads the 5 runtime status columns for one Single-group bucket (or `No <Group>`) across
 * authorized profiles using `label_view: "rows"`, exact filtered per-status totals, independent
 * per-profile cursors, and healthy-only failure/denial reporting (no local slicing).
 */
export function useSessionsBoardStatusLane(options: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  baseFilters: SessionListFilters;
  localLens: ProfileScopeParams;
  sort: SessionListSort;
  labelView: SessionLabelViewState;
  labelSources: LabelSourcesLookup;
  bucket: BoardStatusLaneBucket;
  enabled: boolean;
}) {
  return useTogetherBoardColumns({
    sources: options.sources,
    scope: options.scope,
    shared: options.baseFilters,
    localLens: options.localLens,
    sort: options.sort,
    labelView: options.labelView,
    labelSources: options.labelSources,
    bucket: options.bucket,
    enabled: options.enabled,
  });
}
