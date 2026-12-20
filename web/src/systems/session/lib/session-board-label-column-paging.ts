import { type Locale } from "@compozy/i18n";
import {
  emptyBoardLabelPagingState,
  type BoardLabelPagingState,
} from "./session-board-label-query";
import { retryGatedBoardLabelHead } from "./session-board-label-retry";
import { type LabeledCatalogGateStore } from "./session-labeled-catalog-gate";
import { type CompiledSourceLabelRead } from "./session-labels-query-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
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

export function retryBoardColumnFailedTargets(
  input: {
    retryTargets: ReadonlyArray<{ sk: string; index: number; filters: SessionListFilters }>;
    slots: readonly BoardColumnRawSlot[];
    queries: readonly BoardColumnQueryResult[];
    gateStore: LabeledCatalogGateStore | null;
    capturedResetKey: string;
    setPagingState: (updater: (prev: BoardLabelPagingState) => BoardLabelPagingState) => void;
  },
  locale: Locale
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
