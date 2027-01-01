import type { UIMessage } from "ai";
import { createContext } from "react";

import type { SessionInteractionRecord, SessionPayload } from "../types";

export interface SessionRuntimeRenderContextValue {
  durableMessageIds: ReadonlySet<string>;
  /**
   * Decisions the daemon settled without a transcript answer (expired at a daemon
   * restart), keyed by the provider request id the transcript's permission/clarify
   * parts carry. Empty when nothing on screen is undecided.
   */
  expiredInteractions: ReadonlyMap<string, SessionInteractionRecord>;
  /**
   * Decisions the daemon applied, keyed the same way, carrying `resolved_by` for the
   * transcript's receipts. Empty when nothing on screen is decided or nothing was read.
   */
  resolvedInteractions: ReadonlyMap<string, SessionInteractionRecord>;
  resetRuntime?: () => void;
  sendDetachedPrompt?: (message: UIMessage) => Promise<void>;
  /** True when an open permission or clarification exists (cancelable by Stop and rewind). */
  hasOpenDecision?: boolean;
  /** True when queued operator inputs exist or the queue read is unresolved (blocks rewind). */
  hasPendingInputs?: boolean;
  rewindBlocked?: boolean;
  /**
   * The daemon reports a turn in flight for this session (its detail read model),
   * including one started outside this page — the CLI, another window, a reload.
   */
  sessionRunning?: boolean;
  /** Owner profile name from the already-resolved session detail, when available. */
  sessionProfileName?: string;
  sessionInstanceId?: string;
  /** Whether the resolved session detail is archived. */
  sessionArchived?: boolean;
  /** What the last restart did to the session. Absent when the daemon did not stop it. */
  sessionRestart?: SessionPayload["restart"];
  /** The interrupted turn whose question from before a restart still waits for an answer. */
  sessionQuestionTurnId?: string;
  /** True once the owning runtime has resolved the session payload. */
  sessionResolved?: boolean;
  sessionId: string;
  workspaceId: string;
}

export const SessionRuntimeRenderContext = createContext<SessionRuntimeRenderContextValue | null>(
  null
);
