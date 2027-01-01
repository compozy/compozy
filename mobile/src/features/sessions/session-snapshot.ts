import {
  INITIAL_TRANSCRIPT_STREAM_STATE,
  type TranscriptEntry,
  type TranscriptStreamState,
} from "@compozy/client-core";

import type { SessionSummary, TranscriptMessage } from "@/data/sessions";

import type { QueuedPrompt } from "./composer/queued-prompts";
import type { SendFeedback } from "./composer/send-feedback";
import type { OutgoingPrompt } from "./transcript/outgoing-message";

/** What a screen reads from an open session. */
export interface SessionSnapshot {
  /** "unreachable" only when nothing loaded yet. A loaded transcript stays on the screen. */
  status: "loading" | "unreachable" | "ready";
  stream: TranscriptStreamState;
  entries: TranscriptEntry<TranscriptMessage>[];
  summary: SessionSummary | null;
  /** The user's prompts on their way, or not sent. They show below the transcript. */
  outgoing: OutgoingPrompt[];
  /** The computer's queue in its order. It shows above the composer. */
  queued: QueuedPrompt[];
  /** What happened to the last prompt, for a short time. */
  feedback: SendFeedback | null;
  loadingOlder: boolean;
  /** The last read of an older page got no answer. */
  olderFailed: boolean;
  /** The first message of the session is loaded. */
  atStart: boolean;
  stopping: boolean;
}

/** The session before its first read. */
export const FIRST_SNAPSHOT: SessionSnapshot = {
  status: "loading",
  stream: INITIAL_TRANSCRIPT_STREAM_STATE,
  entries: [],
  summary: null,
  outgoing: [],
  queued: [],
  feedback: null,
  loadingOlder: false,
  olderFailed: false,
  atStart: false,
  stopping: false,
};
