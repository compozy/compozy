import { hashKey, type QueryCache, type QueryClient, type QueryKey } from "@tanstack/react-query";
import {
  isCachedInheritedTranscriptUnavailable,
  isInheritedTranscriptUnavailable,
} from "./session-inherited-transcript";

const deniedReadsByCache = new WeakMap<QueryCache, Set<string>>();

function isSessionAccessRead(key: QueryKey): boolean {
  if (key[0] !== "computer" || key[2] !== "sessions") return false;
  if (key[3] === "by-id") return key.length === 6;
  if (key[3] !== "workspace" || key[5] !== "detail") return false;
  return (
    key.length === 7 ||
    (key.length === 8 && (key[7] === "transcript" || key[7] === "inherited-transcript"))
  );
}

/**
 * One registry per QueryCache, not per pane. Its subscriber shares the cache's lifetime
 * and captures results even while the pane is closed. Only denied read identities are
 * retained; cache eviction, transient errors and manual cache writes cannot reauthorize them.
 */
export function sessionDeniedReadHashes(client: QueryClient): ReadonlySet<string> {
  const cache = client.getQueryCache();
  const existing = deniedReadsByCache.get(cache);
  if (existing) return existing;
  const denied = new Set<string>();
  deniedReadsByCache.set(cache, denied);
  for (const query of cache.getAll()) {
    if (
      isSessionAccessRead(query.queryKey) &&
      (isInheritedTranscriptUnavailable(query.state.error) ||
        isInheritedTranscriptUnavailable(query.state.fetchFailureReason) ||
        isCachedInheritedTranscriptUnavailable(query.state.data))
    ) {
      denied.add(query.queryHash);
    }
  }
  cache.subscribe(event => {
    if (event.type !== "updated" || !isSessionAccessRead(event.query.queryKey)) return;
    const { query, action } = event;
    if (
      ((action.type === "error" || action.type === "failed") &&
        isInheritedTranscriptUnavailable(action.error)) ||
      isCachedInheritedTranscriptUnavailable(query.state.data)
    ) {
      denied.add(query.queryHash);
    } else if (action.type === "success" && !action.manual) {
      denied.delete(query.queryHash);
    }
  });
  return denied;
}

/** Read-only snapshot; mounting a consumer must not create a subscription during render. */
export function hasSessionReadDenial(client: QueryClient, queryKey: QueryKey): boolean {
  return deniedReadsByCache.get(client.getQueryCache())?.has(hashKey(queryKey)) === true;
}
