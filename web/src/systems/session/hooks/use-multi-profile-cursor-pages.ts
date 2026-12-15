import { useQueries } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { SessionLabelApiError } from "../adapters/session-labels-api";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export function isDeniedLabelQueryError(error: unknown): boolean {
  if (error instanceof SessionApiError) {
    return error.status === 403 || error.code === "session_label_forbidden";
  }
  if (error instanceof SessionLabelApiError) {
    return error.status === 403 || error.labelCode === "session_label_forbidden";
  }
  if (typeof error === "object" && error !== null) {
    const status = "status" in error ? (error as { status?: unknown }).status : undefined;
    const code = "code" in error ? (error as { code?: unknown }).code : undefined;
    return status === 403 || code === "session_label_forbidden";
  }
  return false;
}

export interface MultiProfileCursorSpec {
  sk: string;
  filters: SessionListFilters;
}

export interface MultiProfileCursorEntry<TSpec extends MultiProfileCursorSpec> {
  spec: TSpec;
  status: "ok" | "unavailable";
  denied: boolean;
  retryable: boolean;
  loading: boolean;
  loadingMore: boolean;
  pages: SessionCatalogPageResponse[];
  nextCursor: string | undefined;
}

/**
 * Shared per-profile cursor continuation and page-failure engine for single-computer multi-profile
 * label reads (catalog, label sections, and Pinned):
 * - Permanently resets saved cursors on signature transitions so lost/restored profiles never
 *   resurrect stale cursors.
 * - Detects errors across every loaded page (not only first/last), removes failed profiles from
 *   live results until a fresh page 1 succeeds, excludes denied (403) profiles from Retry, and
 *   rebuilds retryable profiles cleanly from page 1 without replaying failed cursors.
 */
export function useMultiProfileCursorPages<TSpec extends MultiProfileCursorSpec>({
  specs,
  signature,
  computerId,
  enabled,
}: {
  specs: readonly TSpec[];
  signature: string;
  computerId: ComputerId;
  enabled: boolean;
}): {
  entries: MultiProfileCursorEntry<TSpec>[];
  loading: boolean;
  loadingMore: boolean;
  retryableFailed: boolean;
  loadMoreFailed: boolean;
  hasAnyFailure: boolean;
  pushCursor: (sourceKey: string, nextCursor: string) => void;
  retryFailed: () => void;
} {
  const [cursorState, setCursorState] = useState<{
    sig: string;
    bySource: Record<string, string[]>;
  }>({ sig: signature, bySource: {} });
  if (cursorState.sig !== signature) {
    setCursorState({ sig: signature, bySource: {} });
  }
  const activeCursors = cursorState.sig === signature ? cursorState.bySource : {};

  const [rebuildingState, setRebuildingState] = useState<{
    sig: string;
    bySource: Record<string, number>;
  }>({ sig: signature, bySource: {} });
  if (rebuildingState.sig !== signature) {
    setRebuildingState({ sig: signature, bySource: {} });
  }
  const activeRebuilding = rebuildingState.sig === signature ? rebuildingState.bySource : {};

  const slotDefs = specs.flatMap(spec => {
    const extraCursors = activeCursors[spec.sk] ?? [];
    return [
      { spec, cursor: undefined as string | undefined },
      ...extraCursors.map(cursor => ({ spec, cursor })),
    ];
  });

  const queries = useQueries({
    queries: slotDefs.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.spec.filters, slot.cursor, computerId),
      enabled,
    })),
  });

  const queryBySource = new Map<string, (typeof queries)[number][]>();
  slotDefs.forEach((slot, index) => {
    const list = queryBySource.get(slot.spec.sk) ?? [];
    list.push(queries[index]!);
    queryBySource.set(slot.spec.sk, list);
  });

  const clearedRebuilds: string[] = [];
  const entries: MultiProfileCursorEntry<TSpec>[] = [];
  let loading = false;
  let loadingMore = false;
  let retryableFailed = false;
  let loadMoreFailed = false;
  let hasAnyFailure = false;

  for (const spec of specs) {
    const sourceQueries = queryBySource.get(spec.sk) ?? [];
    const firstQ = sourceQueries[0];
    const lastQ = sourceQueries.at(-1);
    const erroredQueries = sourceQueries.filter(q => q.isError);
    const hasError = erroredQueries.length > 0;
    const denied = erroredQueries.some(q => isDeniedLabelQueryError(q.error));
    const retryable = hasError && !denied;

    const rebuildFloor = activeRebuilding[spec.sk];
    const awaitingRebuild =
      rebuildFloor !== undefined &&
      (!firstQ || firstQ.isError || firstQ.isFetching || firstQ.dataUpdatedAt <= rebuildFloor);
    if (rebuildFloor !== undefined && !awaitingRebuild) {
      clearedRebuilds.push(spec.sk);
    }

    const entryLoading = firstQ?.isLoading === true || awaitingRebuild;
    const entryLoadingMore = sourceQueries.length > 1 && lastQ?.isFetching === true;
    if (entryLoading) loading = true;
    if (entryLoadingMore) loadingMore = true;
    if (hasError) hasAnyFailure = true;
    if (retryable) {
      retryableFailed = true;
      if (sourceQueries.length > 1 && erroredQueries.some(q => q !== firstQ)) {
        loadMoreFailed = true;
      }
    }

    if (hasError || awaitingRebuild) {
      entries.push({
        spec,
        status: "unavailable",
        denied,
        retryable,
        loading: entryLoading,
        loadingMore: entryLoadingMore,
        pages: [],
        nextCursor: undefined,
      });
      continue;
    }

    const pages: SessionCatalogPageResponse[] = [];
    for (const q of sourceQueries) {
      if (q.data) pages.push(q.data);
    }
    const lastPage = pages.at(-1);
    const nextCursor =
      lastPage?.page.has_more && lastPage.page.next_cursor ? lastPage.page.next_cursor : undefined;
    entries.push({
      spec,
      status: "ok",
      denied: false,
      retryable: false,
      loading: entryLoading,
      loadingMore: entryLoadingMore,
      pages,
      nextCursor,
    });
  }

  if (clearedRebuilds.length > 0) {
    const nextMap: Record<string, number> = { ...activeRebuilding };
    for (const key of clearedRebuilds) delete nextMap[key];
    setRebuildingState({ sig: signature, bySource: nextMap });
  }

  const pushCursor = (targetKey: string, nextCursor: string) => {
    setCursorState(prev => {
      const base = prev.sig === signature ? prev.bySource : {};
      const existing = base[targetKey] ?? [];
      if (existing.includes(nextCursor)) return prev;
      return {
        sig: signature,
        bySource: { ...base, [targetKey]: [...existing, nextCursor] },
      };
    });
  };

  const retryFailed = () => {
    const retryableKeys: string[] = [];
    for (const entry of entries) {
      if (entry.retryable && !entry.denied) retryableKeys.push(entry.spec.sk);
    }
    if (retryableKeys.length === 0) return;
    const retrySet = new Set(retryableKeys);

    setCursorState(prev => {
      const base = prev.sig === signature ? prev.bySource : {};
      const next: Record<string, string[]> = {};
      for (const [key, cursors] of Object.entries(base)) {
        if (!retrySet.has(key)) next[key] = cursors;
      }
      return { sig: signature, bySource: next };
    });

    setRebuildingState(prev => {
      const base = prev.sig === signature ? prev.bySource : {};
      const next: Record<string, number> = { ...base };
      for (const key of retryableKeys) {
        const firstQ = queryBySource.get(key)?.[0];
        next[key] = firstQ?.dataUpdatedAt ?? 0;
      }
      return { sig: signature, bySource: next };
    });

    for (const key of retryableKeys) {
      const firstQ = queryBySource.get(key)?.[0];
      if (firstQ) void firstQ.refetch();
    }
  };

  return {
    entries,
    loading,
    loadingMore,
    retryableFailed,
    loadMoreFailed,
    hasAnyFailure,
    pushCursor,
    retryFailed,
  };
}
