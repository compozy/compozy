import { useMemo, type ReactNode } from "react";
import type { ThreadMessage } from "@assistant-ui/react";

import { sessionMessageReplyIndex } from "./session-message-replies";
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

  return (
    <SessionTransportContext.Provider value={transport}>
      <SessionDecisionMessagesContext.Provider value={decisionMessages}>
        <SessionTranscriptHasMessagesContext.Provider value={messages.length > 0}>
          <SessionTranscriptMessagesContext.Provider value={messages}>
            <SessionMessageReplyIndexContext.Provider value={sessionMessageReplyIndex(messages)}>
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
