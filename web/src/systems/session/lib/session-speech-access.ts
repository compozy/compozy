import { hashKey, type QueryClient, type QueryKey } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import { sessionDeniedReadHashes } from "./session-read-denials";
import type { SpeechKey, SpeechScope } from "./session-speech-types";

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
  const denied = sessionDeniedReadHashes(client);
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
