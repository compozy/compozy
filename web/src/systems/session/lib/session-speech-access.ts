import type { QueryClient, QueryKey } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import {
  isCachedInheritedTranscriptUnavailable,
  isInheritedTranscriptUnavailable,
} from "./session-inherited-transcript";
import type { SpeechKey } from "./session-speech-types";

function readDenied(client: QueryClient, queryKey: QueryKey): boolean {
  const state = client.getQueryState(queryKey);
  return (
    isCachedInheritedTranscriptUnavailable(state?.data) ||
    isInheritedTranscriptUnavailable(state?.error)
  );
}

/** A missing cache entry may mean virtual-window eviction, not source loss. */
export function inheritedSpeechAccessLost(client: QueryClient, key: SpeechKey): boolean {
  const keys = sessionKeys.forComputer(key.computerId);
  return (
    key.inheritedPath?.some(
      (sessionId, index) =>
        readDenied(client, keys.inheritedTranscript(key.workspaceId, sessionId)) ||
        (index > 0 && readDenied(client, keys.detail(key.workspaceId, sessionId)))
    ) ?? false
  );
}
