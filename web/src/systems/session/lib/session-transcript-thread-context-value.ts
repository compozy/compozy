import {
  sessionMessageReplyIndex,
  type SessionMessageReplyIndex,
} from "@compozy/client-core/transcript";
import { createContext } from "react";
import type { ThreadMessage } from "@assistant-ui/react";

import type { SessionTransportSnapshot } from "./session-transport";

export type SessionTranscriptThreadStatus = "pending" | "error" | "success";

export interface SessionTranscriptThreadState {
  messages: readonly ThreadMessage[];
  status: SessionTranscriptThreadStatus;
  error: Error | null;
  hasOlder: boolean;
  isFetchingOlder: boolean;
  isPending: boolean;
  isError: boolean;
  loadOlder: () => void;
  retry: () => void;
}

export const SessionTranscriptMessagesContext = createContext<readonly ThreadMessage[] | undefined>(
  undefined
);
/** Whether the transcript holds messages: it does not wake its readers on a streamed delta. */
export const SessionTranscriptHasMessagesContext = createContext<boolean | undefined>(undefined);
/**
 * The session messages of the transcript, as the cards read them. A streamed delta wakes no card
 * while it changes no session message. Without a provider no reply is loaded.
 */
export const SessionMessageReplyIndexContext = createContext<SessionMessageReplyIndex>(
  sessionMessageReplyIndex([])
);
export const SessionDecisionMessagesContext = createContext<readonly ThreadMessage[] | undefined>(
  undefined
);
export const SessionTranscriptStatusContext = createContext<
  SessionTranscriptThreadStatus | undefined
>(undefined);
export const SessionTranscriptErrorContext = createContext<Error | null | undefined>(undefined);
export const SessionTranscriptRetryContext = createContext<(() => void) | undefined>(undefined);
export const SessionTranscriptHasOlderContext = createContext<boolean | undefined>(undefined);
export const SessionTranscriptFetchingOlderContext = createContext<boolean | undefined>(undefined);
export const SessionTranscriptLoadOlderContext = createContext<(() => void) | undefined>(undefined);

/** The live-view transport facts plus the one recovery verb (Try again). */
export interface SessionTransportState extends SessionTransportSnapshot {
  retry: () => void;
}

export const SessionTransportContext = createContext<SessionTransportState | undefined>(undefined);
