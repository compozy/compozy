import {
  hashKey,
  type QueryCacheNotifyEvent,
  type QueryClient,
  type QueryKey,
} from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import {
  isCachedInheritedTranscriptUnavailable,
  isInheritedTranscriptUnavailable,
} from "./session-inherited-transcript";
import type { SpeechKey, SpeechScope } from "./session-speech-types";

function readDenied(client: QueryClient, queryKey: QueryKey): boolean {
  const state = client.getQueryState(queryKey);
  return (
    isCachedInheritedTranscriptUnavailable(state?.data) ||
    isInheritedTranscriptUnavailable(state?.error)
  );
}

/** A missing cache entry may mean virtual-window eviction, not source loss. */
function inheritedSpeechAccessLost(client: QueryClient, key: SpeechKey): boolean {
  const keys = sessionKeys.forComputer(key.computerId);
  const workspaceId = key.inheritedWorkspaceId ?? key.workspaceId;
  return (
    key.inheritedPath?.some(
      (sessionId, index) =>
        readDenied(client, keys.inheritedTranscript(workspaceId, sessionId)) ||
        (index > 0 && readDenied(client, keys.detail(workspaceId, sessionId)))
    ) ?? false
  );
}

function ownerReadKeys(scope: SpeechScope): QueryKey[] {
  const keys = sessionKeys.forComputer(scope.computerId);
  return [
    keys.transcript(scope.workspaceId, scope.sessionId),
    keys.detail(scope.workspaceId, scope.sessionId),
  ];
}

/** Keep confirmed owner denial until that exact read succeeds; transient failures cannot reauthorize. */
export function createInheritedSpeechAccessTracker(client: QueryClient, scope: SpeechScope) {
  const ownerKeys = ownerReadKeys(scope);
  const ownerHashes = new Set(ownerKeys.map(key => hashKey(key)));
  const denied = new Set(ownerKeys.filter(key => readDenied(client, key)).map(key => hashKey(key)));
  return {
    observe(event: QueryCacheNotifyEvent) {
      if (event.type !== "updated" || !ownerHashes.has(event.query.queryHash)) return;
      if (event.action.type === "error" && isInheritedTranscriptUnavailable(event.action.error)) {
        denied.add(event.query.queryHash);
      } else if (event.action.type === "success" && !event.action.manual) {
        denied.delete(event.query.queryHash);
      }
    },
    accessLost(key: SpeechKey) {
      return denied.size > 0 || inheritedSpeechAccessLost(client, key);
    },
  };
}
