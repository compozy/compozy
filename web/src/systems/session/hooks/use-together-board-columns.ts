import { readCachedOfflineRowsForComputer } from "../lib/session-offline-catalog";
import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  SESSION_BOARD_COLUMNS,
  type SessionBoardColumnId,
  type SessionBoardPayload,
} from "../lib/session-board-contract";
import {
  collectLabelSortedBoardEntries,
  mergeBoardOrderedEntries,
} from "../lib/session-board-label-query";
import {
  SESSION_BOARD_PAGE_SIZE,
  SESSION_BOARD_REFETCH_MS,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import type { SessionListSort } from "../lib/session-list-preferences";
import { mergeTogetherFlatRows, type TogetherFlatPageEntry } from "../lib/session-list-together";
import { sessionRowKey } from "../lib/session-row-ref";
import type { LabelSourcesLookup } from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListFilters } from "../types";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionsBoardColumnView } from "./use-sessions-board";
import {
  appendMultiCursor,
  boardFilterSpecsForSource,
  pruneMultiBoardCursors,
  resolveMultiBoardFailure,
  summarizeMultiQuerySlots,
  type MultiPageSlot,
  type MultiQuerySlotResult,
} from "./use-sessions-board-multi-pages";

interface ColumnSlot extends MultiPageSlot {
  columnId: SessionBoardColumnId;
}

function recordColumnProvenance(
  entries: readonly TogetherFlatPageEntry[],
  computerBySessionId: Map<string, SessionRowComputerInfo>
): void {
  for (const entry of entries) {
    if (!isRemoteComputerId(entry.source.key)) continue;
    const info: SessionRowComputerInfo = {
      id: entry.source.key,
      name: entry.source.name,
      platform: entry.source.computer.platform,
      iconKind: entry.source.computer.iconKind,
      offline: entry.source.read === "offline",
    };
    for (const session of entry.sessions) {
      computerBySessionId.set(
        sessionRowKey({ computerId: entry.source.key, sessionId: session.id }),
        info
      );
    }
  }
}

function buildTogetherColumnView(input: {
  column: { id: SessionBoardColumnId; label: string };
  answered: readonly ComputerSessionsSource[];
  slots: readonly ColumnSlot[];
  queries: readonly MultiQuerySlotResult[];
  queryClient: QueryClient | undefined;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
  onLoadMore: (columnId: SessionBoardColumnId, targetKey: string, cursor: string) => void;
  onResetCursors: (columnId: SessionBoardColumnId, specKeys: ReadonlySet<string>) => void;
  computerBySessionId: Map<string, SessionRowComputerInfo>;
}): SessionsBoardColumnView {
  const {
    column,
    answered,
    slots,
    queries,
    queryClient,
    sort,
    labelView,
    labelSources,
    onLoadMore,
    onResetCursors,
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
  const summary = summarizeMultiQuerySlots(colSlots, colQueries);

  let count = 0;
  let hasCount = false;
  const entries: TogetherFlatPageEntry[] = [];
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

  recordColumnProvenance(entries, computerBySessionId);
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
    nextKey = next?.computerId ?? null;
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
      if (summary.resetSpecsOnRetry.size > 0) {
        onResetCursors(column.id, summary.resetSpecsOnRetry);
      }
      for (const idx of summary.retryableSlotIndices) {
        const slot = colSlots[idx];
        if (slot?.source.read === "ok" && !slot.emptyRemoteMatch) void colQueries[idx]?.refetch();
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
}): {
  columns: SessionsBoardColumnView[] | null;
  computerBySessionId: Map<string, SessionRowComputerInfo>;
} {
  const { sources, scope, shared, localLens, sort, enabled, labelView, labelSources } = options;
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
    labelSources?.sources.map(
      src => `${src.computerId}:${src.profileId}:${src.revision}:${src.status}`
    ),
  ]);
  const [cursorState, setCursorState] = useState<{
    resetKey: string;
    cursors: Record<string, string[]>;
  }>({ resetKey: "", cursors: {} });
  const activeCursors = cursorState.resetKey === resetKey ? cursorState.cursors : {};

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
        answered.length > 1
      );
      for (const spec of specs) {
        const filters: SessionListFilters = {
          ...spec.filters,
          board_column: [column.id],
          limit: SESSION_BOARD_PAGE_SIZE,
          skip_total: true,
        };
        const cursorKey = spec.specKey ?? source.key;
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
        const bucketKey = `${column.id}:${cursorKey}`;
        for (const cursor of activeCursors[bucketKey] ??
          activeCursors[`${column.id}:${source.key}`] ??
          []) {
          slots.push({
            columnId: column.id,
            specKey: cursorKey,
            profileId: spec.profileId,
            catalogRevision: spec.catalogRevision,
            source,
            sourceIndex: index,
            filters,
            emptyRemoteMatch: spec.emptyRemoteMatch,
            cursor,
          });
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

  const computerBySessionId = new Map<string, SessionRowComputerInfo>();
  if (!enabled) return { columns: null, computerBySessionId };

  const onLoadMore = (columnId: SessionBoardColumnId, targetKey: string, cursor: string) => {
    setCursorState(prev => appendMultiCursor(prev, resetKey, `${columnId}:${targetKey}`, cursor));
  };
  const onResetCursors = (columnId: SessionBoardColumnId, specKeys: ReadonlySet<string>) => {
    const keys = [...specKeys].map(sk => `${columnId}:${sk}`);
    setCursorState(prev => pruneMultiBoardCursors(prev, resetKey, keys));
  };
  const columns = SESSION_BOARD_COLUMNS.map(column =>
    buildTogetherColumnView({
      column,
      answered,
      slots,
      queries,
      queryClient,
      sort,
      labelView,
      labelSources,
      onLoadMore,
      onResetCursors,
      computerBySessionId,
    })
  );
  return { columns, computerBySessionId };
}
