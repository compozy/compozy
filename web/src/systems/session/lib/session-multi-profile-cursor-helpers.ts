import type { UseQueryResult } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  isLabeledCatalogDeniedError,
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateEntry,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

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

export interface SourceFailureRecord {
  kind: "error" | "denied";
  fromContinuation: boolean;
  retrying: boolean;
  retryToken: number;
}

export interface HeadGateInfo {
  headHash: string;
  entry: LabeledCatalogGateEntry | null;
}

export function buildMultiProfileHeadGateMap<TSpec extends MultiProfileCursorSpec>(
  specs: readonly TSpec[],
  computerId: ComputerId,
  gateStore: LabeledCatalogGateStore | null
) {
  const headGateBySpec = new Map<string, HeadGateInfo>();
  for (const spec of specs) {
    const headHash = labeledCatalogPageHeadHash(spec.filters, computerId);
    if (headHash) {
      headGateBySpec.set(spec.sk, { headHash, entry: gateStore?.get(headHash) ?? null });
    }
  }
  return headGateBySpec;
}

export function buildMultiProfileSlotDefs<TSpec extends MultiProfileCursorSpec>(
  specs: readonly TSpec[],
  headGateBySpec: ReadonlyMap<string, HeadGateInfo>,
  activeCursors: Record<string, string[]>
) {
  return specs.flatMap(spec => {
    const gateEntry = headGateBySpec.get(spec.sk)?.entry ?? null;
    const extraCursors = gateEntry !== null ? [] : (activeCursors[spec.sk] ?? []);
    return [
      { spec, cursor: undefined as string | undefined, gateEntry },
      ...extraCursors.map(cursor => ({ spec, cursor, gateEntry: null })),
    ];
  });
}

export function evaluateMultiProfileCursorEntries<TSpec extends MultiProfileCursorSpec>(input: {
  specs: readonly TSpec[];
  queryBySource: ReadonlyMap<string, readonly UseQueryResult<SessionCatalogPageResponse>[]>;
  headGateBySpec: ReadonlyMap<string, HeadGateInfo>;
  activeCursors: Record<string, string[]>;
  activeFailed: Record<string, SourceFailureRecord>;
  enabled: boolean;
}) {
  const { specs, queryBySource, headGateBySpec, activeCursors, activeFailed, enabled } = input;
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
    const liveDenied = erroredQueries.some(q => isLabeledCatalogDeniedError(q.error));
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

  return {
    entries,
    cursorsToPrune,
    nextFailedUpdates,
    hasFailedUpdates,
    loading,
    loadingMore,
    retryableFailed,
    loadMoreFailed,
    hasAnyFailure,
  };
}

export function omitCursorKeys(
  bySource: Record<string, string[]>,
  keysToRemove: ReadonlySet<string>
) {
  const next: Record<string, string[]> = {};
  for (const [key, cursors] of Object.entries(bySource)) {
    if (!keysToRemove.has(key)) next[key] = cursors;
  }
  return next;
}

export function planMultiProfileRetries<TSpec extends MultiProfileCursorSpec>(input: {
  keys: readonly string[];
  entries: readonly MultiProfileCursorEntry<TSpec>[];
  specs: readonly TSpec[];
  headGateBySpec: ReadonlyMap<string, HeadGateInfo>;
  gateStore: LabeledCatalogGateStore | null;
}) {
  const { keys, entries, specs, headGateBySpec, gateStore } = input;
  const entryByKey = new Map(entries.map(item => [item.spec.sk, item]));
  const specByKey = new Map(specs.map(item => [item.sk, item]));
  const retryableKeys: string[] = [];
  for (const key of keys) {
    const entry = entryByKey.get(key);
    if (entry && entry.retryable && !entry.denied) retryableKeys.push(key);
  }
  const localRetryKeys: string[] = [];
  const gatedRetries: Array<{
    key: string;
    headHash: string;
    filters: SessionListFilters;
  }> = [];
  for (const key of retryableKeys) {
    const gateInfo = headGateBySpec.get(key);
    if (gateInfo?.entry && gateStore) {
      const spec = specByKey.get(key);
      if (spec && gateStore.markRetrying(gateInfo.headHash)) {
        gatedRetries.push({ key, headHash: gateInfo.headHash, filters: spec.filters });
      }
    } else {
      localRetryKeys.push(key);
    }
  }
  return { retryableKeys, localRetryKeys, gatedRetries };
}

export function settleLocalRetryFailureState(
  prev: { sig: string; bySource: Record<string, SourceFailureRecord> },
  signature: string,
  key: string,
  token: number,
  result: { isError: boolean; data: SessionCatalogPageResponse | undefined; error: unknown }
) {
  if (prev.sig !== signature) return prev;
  const current = prev.bySource[key];
  if (!current || current.retryToken !== token) return prev;
  const next = { ...prev.bySource };
  const succeeded = !result.isError && result.data !== undefined;
  if (succeeded) {
    delete next[key];
  } else {
    next[key] = {
      kind: isLabeledCatalogDeniedError(result.error) ? "denied" : "error",
      fromContinuation: false,
      retrying: false,
      retryToken: token,
    };
  }
  return { sig: signature, bySource: next };
}
