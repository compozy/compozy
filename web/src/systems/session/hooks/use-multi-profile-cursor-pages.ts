import { hashKey, QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useEffect, useEffectEvent, useRef, useState } from "react";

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

interface SourceFailureRecord {
  kind: "error" | "denied";
  fromContinuation: boolean;
  retrying: boolean;
  retryToken: number;
}

/**
 * Shared per-profile cursor continuation and page-failure engine for single-computer multi-profile
 * label reads (catalog, label sections, and Pinned):
 * - Permanently resets saved cursors and failures on signature transitions.
 * - Immediately discards failed/denied continuations on error so background invalidations cannot
 *   replay a failed cursor or restore a failed profile without an explicit fresh page-1 rebuild.
 * - Tracks explicit retry via deterministic token settlement (never wall-clock timestamps), so
 *   repeated failures clear busy state and remain retryable while equal-timestamp recoveries succeed.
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
  retrySource: (sourceKey: string) => void;
  retryFailed: () => void;
} {
  const queryClient = useContext(QueryClientContext);
  const mountedRef = useRef(true);
  const retryTokenRef = useRef(0);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const [cursorState, setCursorState] = useState<{
    sig: string;
    bySource: Record<string, string[]>;
  }>({ sig: signature, bySource: {} });
  if (cursorState.sig !== signature) {
    setCursorState({ sig: signature, bySource: {} });
  }
  const activeCursors = cursorState.sig === signature ? cursorState.bySource : {};

  const [failedState, setFailedState] = useState<{
    sig: string;
    bySource: Record<string, SourceFailureRecord>;
  }>({ sig: signature, bySource: {} });
  if (failedState.sig !== signature) {
    setFailedState({ sig: signature, bySource: {} });
  }
  const activeFailed = failedState.sig === signature ? failedState.bySource : {};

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

  const cursorsToPrune: string[] = [];
  const nextFailedUpdates: Record<string, SourceFailureRecord> = {};
  let hasFailedUpdates = false;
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
    const erroredQueries = enabled ? sourceQueries.filter(q => q.isError) : [];
    const hasLiveError = erroredQueries.length > 0;
    const liveDenied = erroredQueries.some(q => isDeniedLabelQueryError(q.error));
    const liveFromContinuation = sourceQueries.length > 1 && erroredQueries.some(q => q !== firstQ);

    const recorded = activeFailed[spec.sk];
    if (hasLiveError) {
      if ((activeCursors[spec.sk]?.length ?? 0) > 0) {
        cursorsToPrune.push(spec.sk);
      }
      const nextKind = liveDenied || recorded?.kind === "denied" ? "denied" : "error";
      if (!recorded || (!recorded.retrying && recorded.kind !== nextKind)) {
        nextFailedUpdates[spec.sk] = {
          kind: nextKind,
          fromContinuation: recorded?.fromContinuation || liveFromContinuation,
          retrying: false,
          retryToken: recorded?.retryToken ?? 0,
        };
        hasFailedUpdates = true;
      }
    }

    const effectiveFailure = nextFailedUpdates[spec.sk] ?? recorded;
    const unavailable = hasLiveError || effectiveFailure !== undefined;
    const denied = effectiveFailure ? effectiveFailure.kind === "denied" : liveDenied;
    const retrying = effectiveFailure?.retrying === true;
    const retryable = unavailable && !denied && !retrying;
    const fromContinuation = effectiveFailure?.fromContinuation === true || liveFromContinuation;

    const entryLoading = (firstQ?.isLoading === true && !unavailable) || retrying;
    const entryLoadingMore = !unavailable && sourceQueries.length > 1 && lastQ?.isFetching === true;
    if (entryLoading) loading = true;
    if (entryLoadingMore) loadingMore = true;
    if (unavailable) hasAnyFailure = true;
    if (retryable) {
      retryableFailed = true;
      if (fromContinuation) loadMoreFailed = true;
    }

    if (unavailable) {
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

  if (cursorsToPrune.length > 0) {
    const pruneSet = new Set(cursorsToPrune);
    const nextCursors: Record<string, string[]> = {};
    for (const [key, cursors] of Object.entries(activeCursors)) {
      if (!pruneSet.has(key)) nextCursors[key] = cursors;
    }
    setCursorState({ sig: signature, bySource: nextCursors });
  }

  if (hasFailedUpdates) {
    setFailedState({
      sig: signature,
      bySource: { ...activeFailed, ...nextFailedUpdates },
    });
  }

  // Observe genuine non-manual network completions (`action.manual !== true`) for denied (403)
  // head queries so same-revision reauthorization (including byte-identical page-1 payloads)
  // restores page 1 only and re-enables continuation, while keeping explicit Retry required for
  // retryable 503 errors and ignoring manual `setQueryData` writes.
  const deniedHeadsByHash = new Map<string, Array<{ sk: string; filters: SessionListFilters }>>();
  if (queryClient && enabled) {
    for (const spec of specs) {
      const effectiveFailure = nextFailedUpdates[spec.sk] ?? activeFailed[spec.sk];
      if (effectiveFailure?.kind !== "denied") continue;
      const headHash = hashKey(
        sessionCatalogPageQueryOptions(spec.filters, undefined, computerId).queryKey
      );
      const list = deniedHeadsByHash.get(headHash);
      if (list) list.push({ sk: spec.sk, filters: spec.filters });
      else deniedHeadsByHash.set(headHash, [{ sk: spec.sk, filters: spec.filters }]);
    }
  }
  const hasDeniedHeads = deniedHeadsByHash.size > 0;

  const handleDeniedHeadNetworkSuccess = useEffectEvent(
    (queryHash: string, data: SessionCatalogPageResponse | undefined) => {
      const matches = deniedHeadsByHash.get(queryHash);
      if (!matches || !data) return;
      const recoveredKeys: string[] = [];
      for (const match of matches) {
        if (
          match.filters.label_catalog_revision &&
          data.label_catalog_revision &&
          data.label_catalog_revision !== match.filters.label_catalog_revision
        ) {
          continue;
        }
        recoveredKeys.push(match.sk);
      }
      if (recoveredKeys.length === 0) return;
      setCursorState(prev => {
        if (prev.sig !== signature) return prev;
        let removed = false;
        const next: Record<string, string[]> = { ...prev.bySource };
        for (const key of recoveredKeys) {
          if (key in next) {
            delete next[key];
            removed = true;
          }
        }
        return removed ? { sig: signature, bySource: next } : prev;
      });
      setFailedState(prev => {
        if (prev.sig !== signature) return prev;
        let removed = false;
        const next: Record<string, SourceFailureRecord> = { ...prev.bySource };
        for (const key of recoveredKeys) {
          if (next[key]?.kind === "denied") {
            delete next[key];
            removed = true;
          }
        }
        return removed ? { sig: signature, bySource: next } : prev;
      });
    }
  );

  useEffect(() => {
    if (!queryClient || !enabled || !hasDeniedHeads) return;
    return queryClient.getQueryCache().subscribe(event => {
      if (
        event.type !== "updated" ||
        event.action.type !== "success" ||
        event.action.manual === true
      ) {
        return;
      }
      handleDeniedHeadNetworkSuccess(
        event.query.queryHash,
        event.action.data as SessionCatalogPageResponse | undefined
      );
    });
  }, [queryClient, enabled, hasDeniedHeads, signature]);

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

  const retryKeys = (keys: readonly string[]) => {
    const retryableKeys: string[] = [];
    for (const key of keys) {
      const entry = entries.find(item => item.spec.sk === key);
      if (entry && entry.retryable && !entry.denied) retryableKeys.push(key);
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

    const tokens = new Map<string, number>();
    for (const key of retryableKeys) {
      retryTokenRef.current += 1;
      tokens.set(key, retryTokenRef.current);
    }

    setFailedState(prev => {
      const base = prev.sig === signature ? prev.bySource : {};
      const next: Record<string, SourceFailureRecord> = { ...base };
      for (const key of retryableKeys) {
        const existing = base[key];
        next[key] = {
          kind: "error",
          fromContinuation: existing?.fromContinuation ?? false,
          retrying: true,
          retryToken: tokens.get(key)!,
        };
      }
      return { sig: signature, bySource: next };
    });

    for (const key of retryableKeys) {
      const firstQ = queryBySource.get(key)?.[0];
      const token = tokens.get(key)!;
      if (!firstQ) continue;
      void firstQ.refetch().then(result => {
        if (!mountedRef.current) return;
        const succeeded = !result.isError && result.data !== undefined;
        setFailedState(prev => {
          if (prev.sig !== signature) return prev;
          const current = prev.bySource[key];
          if (!current || current.retryToken !== token) return prev;
          const next = { ...prev.bySource };
          if (succeeded) {
            delete next[key];
          } else {
            next[key] = {
              kind: isDeniedLabelQueryError(result.error) ? "denied" : "error",
              fromContinuation: false,
              retrying: false,
              retryToken: token,
            };
          }
          return { sig: signature, bySource: next };
        });
      });
    }
  };

  const retrySource = (sourceKey: string) => {
    retryKeys([sourceKey]);
  };

  const retryFailed = () => {
    retryKeys(entries.map(entry => entry.spec.sk));
  };

  return {
    entries,
    loading,
    loadingMore,
    retryableFailed,
    loadMoreFailed,
    hasAnyFailure,
    pushCursor,
    retrySource,
    retryFailed,
  };
}
