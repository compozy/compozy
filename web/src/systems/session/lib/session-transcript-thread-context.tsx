import { useMemo, type ReactNode } from "react";
import type { ThreadMessage } from "@assistant-ui/react";

import { useQueries } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  sessionMessageReplyIndex,
  sessionReplyKey,
  type SessionMessageReplyIndex,
} from "./session-message-replies";
import {
  sessionDetailOptions,
  sessionOwnerOptions,
  SESSION_NAME_STALE_TIME_MS,
} from "./query-options";
import {
  SessionDecisionMessagesContext,
  SessionMessageReplyIndexContext,
  SessionTranscriptErrorContext,
  SessionTranscriptFetchingOlderContext,
  SessionTranscriptHasMessagesContext,
  SessionTranscriptHasOlderContext,
  SessionTranscriptLoadOlderContext,
  SessionTranscriptMessagesContext,
  SessionTranscriptRetryContext,
  SessionTranscriptStatusContext,
  SessionTransportContext,
  type SessionTranscriptThreadStatus,
  type SessionTransportState,
} from "./session-transcript-thread-context-value";

const noop = () => {};

export function SessionTranscriptThreadProvider({
  children,
  liveMessages,
  messages,
  status,
  error,
  hasOlder = false,
  isFetchingOlder = false,
  loadOlder = noop,
  retry,
  transport,
}: {
  children: ReactNode;
  liveMessages?: readonly ThreadMessage[];
  messages: readonly ThreadMessage[];
  status: SessionTranscriptThreadStatus;
  error: Error | null;
  hasOlder?: boolean;
  isFetchingOlder?: boolean;
  loadOlder?: () => void;
  retry: () => void;
  /** Absent for surfaces with no live stream (read-only, stories): the transport reads live. */
  transport?: SessionTransportState;
}) {
  const decisionMessages = useMemo(
    () => (liveMessages && liveMessages.length > 0 ? [...liveMessages, ...messages] : messages),
    [liveMessages, messages]
  );

  const index = sessionMessageReplyIndex(messages);

  return (
    <SessionTransportContext.Provider value={transport}>
      <SessionDecisionMessagesContext.Provider value={decisionMessages}>
        <SessionTranscriptHasMessagesContext.Provider value={messages.length > 0}>
          <SessionTranscriptMessagesContext.Provider value={messages}>
            <SessionMessageReplyIndexContext.Provider value={index}>
              {index.peers.size > 0 ? <ThreadLabelReads peers={index.peers} /> : null}
              <SessionTranscriptStatusContext.Provider value={status}>
                <SessionTranscriptErrorContext.Provider value={error}>
                  <SessionTranscriptRetryContext.Provider value={retry}>
                    <SessionTranscriptHasOlderContext.Provider value={hasOlder}>
                      <SessionTranscriptFetchingOlderContext.Provider value={isFetchingOlder}>
                        <SessionTranscriptLoadOlderContext.Provider value={loadOlder}>
                          {children}
                        </SessionTranscriptLoadOlderContext.Provider>
                      </SessionTranscriptFetchingOlderContext.Provider>
                    </SessionTranscriptHasOlderContext.Provider>
                  </SessionTranscriptRetryContext.Provider>
                </SessionTranscriptErrorContext.Provider>
              </SessionTranscriptStatusContext.Provider>
            </SessionMessageReplyIndexContext.Provider>
          </SessionTranscriptMessagesContext.Provider>
        </SessionTranscriptHasMessagesContext.Provider>
      </SessionDecisionMessagesContext.Provider>
    </SessionTransportContext.Provider>
  );
}

// An attached observer keeps a pending request alive when its virtual row leaves the viewport.
// Disabled observers never start requests for peers whose cards have not been visible.
function ThreadLabelReads({ peers }: Pick<SessionMessageReplyIndex, "peers">) {
  const computer = useCurrentComputerId();
  const unknown = Array.from(peers.values()).filter(peer => !peer.workspaceId);
  const owners = useQueries({
    queries: unknown.map(peer => ({
      ...sessionOwnerOptions(peer.sessionId, computer),
      enabled: false,
    })),
  });
  const resolved = new Map(peers);
  for (const [i, owner] of owners.entries()) {
    const peer = unknown[i];
    if (!peer || !owner.isSuccess) continue;
    const workspaceId = owner.data.workspace_id || "@user";
    resolved.set(sessionReplyKey(workspaceId, peer.sessionId), {
      workspaceId,
      sessionId: peer.sessionId,
    });
  }
  const queries = [];
  for (const peer of resolved.values()) {
    if (!peer.workspaceId) continue;
    queries.push({
      ...sessionDetailOptions(peer.workspaceId, peer.sessionId, computer),
      staleTime: SESSION_NAME_STALE_TIME_MS,
      enabled: false,
      notifyOnChangeProps: [],
    });
  }
  useQueries({ queries });
  return null;
}
