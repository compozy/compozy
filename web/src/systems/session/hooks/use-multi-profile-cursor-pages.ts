import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useEffect, useRef, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import {
  isLabeledCatalogDeniedError,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateEntry,
} from "../lib/session-labeled-catalog-gate";
import { LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS } from "../lib/session-labeled-head-denial";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";

export function isDeniedLabelQueryError(error: unknown): boolean {
  return isLabeledCatalogDeniedError(error);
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

  const gateStore = useLabeledCatalogGateStore(queryClient, true);
  const headGateBySpec = new Map<
    string,
    { headHash: string; entry: LabeledCatalogGateEntry | null }
  >();
  for (const spec of specs) {
    const headHash = labeledCatalogPageHeadHash(spec.filters, computerId);
    if (headHash) {
      headGateBySpec.set(spec.sk, { headHash, entry: gateStore?.get(headHash) ?? null });
    }
  }

  const slotDefs = specs.flatMap(spec => {
    const gateEntry = headGateBySpec.get(spec.sk)?.entry ?? null;
    const extraCursors = gateEntry !== null ? [] : (activeCursors[spec.sk] ?? []);
    return [
      { spec, cursor: undefined as string | undefined, gateEntry },
      ...extraCursors.map(cursor => ({
        spec,
        cursor,
        gateEntry: null as LabeledCatalogGateEntry | null,
      })),
    ];
  });

  const queries = useQueries({
    queries: slotDefs.map(slot => {
      const barrierBlocked =
        slot.gateEntry === null &&
        Boolean(gateStore?.isPageBlockedByHeadBarrier(slot.spec.filters, slot.cursor, computerId));
      return {
        ...sessionCatalogPageQueryOptions(slot.spec.filters, slot.cursor, computerId),
        ...(slot.gateEntry !== null
          ? LABELED_CATALOG_GATED_QUERY_OPTIONS
          : barrierBlocked
            ? LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS
            : {}),
        enabled: !enabled
          ? false
          : slot.gateEntry === null
            ? true
            : slot.gateEntry.kind === "denied"
              ? (query: { state: { isInvalidated: boolean } }) => query.state.isInvalidated
              : false,
      };
    }),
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
    const gateInfo = headGateBySpec.get(spec.sk);
    const storedGate = gateInfo?.entry ?? null;
    const erroredQueries = enabled ? sourceQueries.filter(q => q.isError) : [];
    const hasLiveError = erroredQueries.length > 0;
    const liveDenied = erroredQueries.some(q => isDeniedLabelQueryError(q.error));
    const liveFromContinuation = sourceQueries.length > 1 && erroredQueries.some(q => q !== firstQ);

    if (storedGate !== null) {
      if ((activeCursors[spec.sk]?.length ?? 0) > 0) {
        cursorsToPrune.push(spec.sk);
      }
      const denied = storedGate.kind === "denied";
      const retrying = storedGate.retrying;
      const retryable = !denied && !retrying;
      const fromContinuation = !storedGate.fromHead;
      const entryLoading = enabled && retrying;
      if (entryLoading) loading = true;
      hasAnyFailure = true;
      if (retryable) {
        retryableFailed = true;
        if (fromContinuation) loadMoreFailed = true;
      }
      entries.push({
        spec,
        status: "unavailable",
        denied,
        retryable,
        loading: entryLoading,
        loadingMore: false,
        pages: [],
        nextCursor: undefined,
      });
      continue;
    }

    if (
      storedGate === null &&
      gateStore?.isPageBlockedByHeadBarrier(spec.filters, undefined, computerId)
    ) {
      if ((activeCursors[spec.sk]?.length ?? 0) > 0) {
        cursorsToPrune.push(spec.sk);
      }
      hasAnyFailure = true;
      entries.push({
        spec,
        status: "unavailable",
        denied: true,
        retryable: false,
        loading: false,
        loadingMore: false,
        pages: [],
        nextCursor: undefined,
      });
      continue;
    }

    const recorded = activeFailed[spec.sk];
    if (hasLiveError) {
      if ((activeCursors[spec.sk]?.length ?? 0) > 0) {
        cursorsToPrune.push(spec.sk);
      }
      const nextKind = liveDenied || recorded?.kind === "denied" ? "denied" : "error";
      const gateOwned = gateInfo !== undefined && (liveDenied || liveFromContinuation);
      if (!gateOwned && (!recorded || (!recorded.retrying && recorded.kind !== nextKind))) {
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

    const entryLoading =
      (enabled && firstQ?.isLoading === true && !unavailable) || (enabled && retrying);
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

    const localRetryKeys: string[] = [];
    const gatedRetries: Array<{
      key: string;
      headHash: string;
      filters: SessionListFilters;
    }> = [];
    for (const key of retryableKeys) {
      const gateInfo = headGateBySpec.get(key);
      if (gateInfo?.entry && gateStore) {
        const spec = specs.find(item => item.sk === key);
        if (spec && gateStore.markRetrying(gateInfo.headHash)) {
          gatedRetries.push({ key, headHash: gateInfo.headHash, filters: spec.filters });
        }
      } else {
        localRetryKeys.push(key);
      }
    }

    for (const item of gatedRetries) {
      const firstQ = queryBySource.get(item.key)?.[0];
      if (!firstQ) continue;
      void firstQ.refetch().then(result => {
        gateStore?.applyRetryOutcome(item.headHash, result, item.filters);
      });
    }

    if (localRetryKeys.length === 0) return;

    const tokens = new Map<string, number>();
    for (const key of localRetryKeys) {
      retryTokenRef.current += 1;
      tokens.set(key, retryTokenRef.current);
    }

    setFailedState(prev => {
      const base = prev.sig === signature ? prev.bySource : {};
      const next: Record<string, SourceFailureRecord> = { ...base };
      for (const key of localRetryKeys) {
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

    for (const key of localRetryKeys) {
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
