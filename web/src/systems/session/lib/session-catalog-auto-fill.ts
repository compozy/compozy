import { SESSION_LIST_MAX_AUTO_PAGES, SESSION_LIST_MIN_THREADS } from "./session-list-view-helpers";

/** Tracks bounded auto-continuation toward a minimum visible thread count. */
export interface CatalogAutoFillState {
  key: string;
  targetThreads: number;
  autoPagesUsed: number;
  lastPageCount: number;
  lastRowCount: number;
  lastCursor: string | undefined;
}

export function initialCatalogAutoFillState(key = "", targetThreads = 0): CatalogAutoFillState {
  return {
    key,
    targetThreads,
    autoPagesUsed: 0,
    lastPageCount: 0,
    lastRowCount: 0,
    lastCursor: undefined,
  };
}

/**
 * Decide whether the catalog should automatically fetch the next page to reach
 * its visible thread target. Returns `{ state, shouldFetch: true }` when a
 * fetch should fire, or `{ state, shouldFetch: false }` when the target is met,
 * the safety cap is reached, a page failed, or the previous continuation made
 * no progress.
 */
export function advanceCatalogAutoFill(
  previous: CatalogAutoFillState,
  input: {
    key: string;
    minThreads: number;
    maxAutoPages?: number;
    loadedPageCount: number;
    rowCount: number;
    threadCount: number;
    hasNextPage: boolean;
    nextCursor: string | undefined;
    isFetching: boolean;
    isError: boolean;
    isPlaceholderData: boolean;
  }
): { state: CatalogAutoFillState; shouldFetch: boolean } {
  const maxAutoPages = input.maxAutoPages ?? SESSION_LIST_MAX_AUTO_PAGES;
  const state =
    previous.key === input.key
      ? previous
      : initialCatalogAutoFillState(input.key, input.minThreads);

  if (
    input.minThreads <= 0 ||
    input.loadedPageCount === 0 ||
    !input.hasNextPage ||
    input.isFetching ||
    input.isError ||
    input.isPlaceholderData
  ) {
    return { state, shouldFetch: false };
  }

  if (input.threadCount >= state.targetThreads || state.autoPagesUsed >= maxAutoPages) {
    return { state, shouldFetch: false };
  }

  // Stop if a continuation page added no new unique rows or repeated the previous cursor.
  if (state.lastPageCount > 0 && input.loadedPageCount > state.lastPageCount) {
    if (input.rowCount <= state.lastRowCount) {
      return { state, shouldFetch: false };
    }
    if (state.lastCursor !== undefined && input.nextCursor === state.lastCursor) {
      return { state, shouldFetch: false };
    }
  }

  return {
    state: {
      key: input.key,
      targetThreads: state.targetThreads,
      autoPagesUsed: state.autoPagesUsed + 1,
      lastPageCount: input.loadedPageCount,
      lastRowCount: input.rowCount,
      lastCursor: input.nextCursor,
    },
    shouldFetch: true,
  };
}

/** Start a fresh bounded auto-fill batch when the user explicitly clicks "Load more". */
export function startCatalogLoadMoreBatch(input: {
  key: string;
  minThreads: number;
  threadCount: number;
  loadedPageCount: number;
  rowCount: number;
  nextCursor: string | undefined;
}): CatalogAutoFillState {
  const step = input.minThreads > 0 ? input.minThreads : SESSION_LIST_MIN_THREADS;
  return {
    key: input.key,
    targetThreads: input.threadCount + step,
    autoPagesUsed: 0,
    lastPageCount: input.loadedPageCount,
    lastRowCount: input.rowCount,
    lastCursor: input.nextCursor,
  };
}
