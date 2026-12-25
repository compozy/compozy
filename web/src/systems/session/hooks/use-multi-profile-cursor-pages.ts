import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useEffect, useRef, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import {
  isLabeledCatalogDeniedError,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
} from "../lib/session-labeled-catalog-gate";
import {
  buildMultiProfileHeadGateMap,
  buildMultiProfileSlotDefs,
  evaluateMultiProfileCursorEntries,
  omitCursorKeys,
  planMultiProfileRetries,
  settleLocalRetryFailureState,
  type MultiProfileCursorEntry,
  type MultiProfileCursorSpec,
  type SourceFailureRecord,
} from "../lib/session-multi-profile-cursor-helpers";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";

export type { MultiProfileCursorEntry, MultiProfileCursorSpec };

export function isDeniedLabelQueryError(error: unknown): boolean {
  return isLabeledCatalogDeniedError(error);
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
  const headGateBySpec = buildMultiProfileHeadGateMap(specs, computerId, gateStore);
  const slotDefs = buildMultiProfileSlotDefs(specs, headGateBySpec, activeCursors);

  const queries = useQueries({
    queries: slotDefs.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.spec.filters, slot.cursor, computerId),
      // `#846`: denied readers keep main recovery triggers; only retryable (503) awaits user Retry.
      ...(slot.gateEntry?.kind === "retryable" ? LABELED_CATALOG_GATED_QUERY_OPTIONS : {}),
      enabled: !enabled ? false : slot.gateEntry?.kind === "retryable" ? false : true,
    })),
  });

  const queryBySource = new Map<string, Array<(typeof queries)[number]>>();
  slotDefs.forEach((slot, index) => {
    const list = queryBySource.get(slot.spec.sk) ?? [];
    list.push(queries[index]!);
    queryBySource.set(slot.spec.sk, list);
  });

  const evaluated = evaluateMultiProfileCursorEntries({
    specs,
    queryBySource,
    headGateBySpec,
    activeCursors,
    activeFailed,
    enabled,
  });

  if (evaluated.cursorsToPrune.length > 0) {
    setCursorState({
      sig: signature,
      bySource: omitCursorKeys(activeCursors, new Set(evaluated.cursorsToPrune)),
    });
  }

  if (evaluated.hasFailedUpdates) {
    setFailedState({
      sig: signature,
      bySource: { ...activeFailed, ...evaluated.nextFailedUpdates },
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
    const { retryableKeys, localRetryKeys, gatedRetries } = planMultiProfileRetries({
      keys,
      entries: evaluated.entries,
      specs,
      headGateBySpec,
      gateStore,
    });
    if (retryableKeys.length === 0) return;

    const retrySet = new Set(retryableKeys);
    setCursorState(prev => ({
      sig: signature,
      bySource: omitCursorKeys(prev.sig === signature ? prev.bySource : {}, retrySet),
    }));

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
        next[key] = {
          kind: "error",
          fromContinuation: base[key]?.fromContinuation ?? false,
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
        setFailedState(prev => settleLocalRetryFailureState(prev, signature, key, token, result));
      });
    }
  };

  return {
    entries: evaluated.entries,
    loading: evaluated.loading,
    loadingMore: evaluated.loadingMore,
    retryableFailed: evaluated.retryableFailed,
    loadMoreFailed: evaluated.loadMoreFailed,
    hasAnyFailure: evaluated.hasAnyFailure,
    pushCursor,
    retrySource: (sourceKey: string) => retryKeys([sourceKey]),
    retryFailed: () => retryKeys(evaluated.entries.map(entry => entry.spec.sk)),
  };
}
