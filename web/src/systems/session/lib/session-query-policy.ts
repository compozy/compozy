import type { QueryClient, QueryKey } from "@tanstack/react-query";

/*
 * Cache policy shared by the session read models. Session detail + transcript
 * are the hot return path for `/agents/:name/sessions/:id`: kept inactive for
 * 30 minutes so tab restores and cross-route returns render from cache
 * immediately. Detail uses bounded live polling; transcript freshness is
 * driven by its SSE tail and explicit recovery reads.
 */

export const SESSION_TRANSCRIPT_STALE_TIME_MS = 10_000;
const SESSION_WARM_CACHE_GC_TIME_MS = 30 * 60 * 1_000;
const SESSION_HEAVY_CACHE_GC_TIME_MS = 10 * 60 * 1_000;

export const SESSION_WARM_CACHE_POLICY = {
  gcTime: SESSION_WARM_CACHE_GC_TIME_MS,
} as const;

/**
 * Retention window for large transcript and tool-artifact infinite queries.
 * Long enough to survive multi-minute tab switches (> 5 min) while capping heap growth
 * alongside the bounded LRU pruner in `session-cache-bounds.ts`.
 */
export const SESSION_HEAVY_CACHE_POLICY = {
  gcTime: SESSION_HEAVY_CACHE_GC_TIME_MS,
} as const;

/** True when `queryKey` starts with every element of `scope`, element by element. */
export function queryKeyHasScope(queryKey: readonly unknown[], scope: readonly unknown[]): boolean {
  // Session IDs and resource names distinguish reads near the end of a shared prefix.
  if (scope.length > queryKey.length) return false;
  for (let index = scope.length - 1; index >= 0; index--) {
    if (queryKey[index] !== scope[index]) return false;
  }
  return true;
}

/** QueryCache.find scans every key, even for an exact match. Use the client's configured hash. */
export function sessionQueryEntry(client: QueryClient, queryKey: QueryKey) {
  return client.getQueryCache().get(client.defaultQueryOptions({ queryKey }).queryHash);
}
