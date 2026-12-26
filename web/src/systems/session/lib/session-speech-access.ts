import { hashKey, type QueryCache, type QueryClient, type QueryKey } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import {
  isCachedInheritedTranscriptUnavailable,
  isInheritedTranscriptUnavailable,
} from "./session-inherited-transcript";
import type { SpeechKey, SpeechScope } from "./session-speech-types";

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
function deniedReadHashes(client: QueryClient): Set<string> {
  const cache = client.getQueryCache();
  const existing = deniedReadsByCache.get(cache);
  if (existing) return existing;
  const denied = new Set<string>();
  deniedReadsByCache.set(cache, denied);
  for (const query of cache.getAll()) {
    if (
      isSessionAccessRead(query.queryKey) &&
      (isInheritedTranscriptUnavailable(query.state.error) ||
        isCachedInheritedTranscriptUnavailable(query.state.data))
    ) {
      denied.add(query.queryHash);
    }
  }
  cache.subscribe(event => {
    if (event.type !== "updated" || !isSessionAccessRead(event.query.queryKey)) return;
    const { query, action } = event;
    if (
      (action.type === "error" && isInheritedTranscriptUnavailable(action.error)) ||
      isCachedInheritedTranscriptUnavailable(query.state.data)
    ) {
      denied.add(query.queryHash);
    } else if (action.type === "success" && !action.manual) {
      denied.delete(query.queryHash);
    }
  });
  return denied;
}

function ownerReadKeys(scope: SpeechScope): QueryKey[] {
  const keys = sessionKeys.forComputer(scope.computerId);
  return [
    keys.transcript(scope.workspaceId, scope.sessionId),
    keys.detail(scope.workspaceId, scope.sessionId),
    ...(scope.profileKey === undefined ? [] : [keys.byId(scope.sessionId, scope.profileKey)]),
  ];
}

/** A missing cache entry alone may mean virtual-window eviction, not source loss. */
export function createSpeechAccessGuard(client: QueryClient, scope: SpeechScope) {
  const denied = deniedReadHashes(client);
  const ownerHashes = ownerReadKeys(scope).map(queryKey => hashKey(queryKey));
  return (key: SpeechKey): boolean => {
    if (ownerHashes.some(hash => denied.has(hash))) return true;
    const keys = sessionKeys.forComputer(key.computerId);
    const workspaceId = key.inheritedWorkspaceId ?? key.workspaceId;
    return (
      key.inheritedPath?.some(
        (sessionId, index) =>
          denied.has(hashKey(keys.inheritedTranscript(workspaceId, sessionId))) ||
          (index > 0 && denied.has(hashKey(keys.detail(workspaceId, sessionId))))
      ) ?? false
    );
  };
}
