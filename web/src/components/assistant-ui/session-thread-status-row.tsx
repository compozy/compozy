import {
  deriveThinkingState,
  SessionThinkingRow,
  type SessionWorkingStatusInput,
  useSessionTranscriptThreadState,
  useSessionTransportState,
} from "@/systems/session";

import { useSessionSubagentRoster } from "@/systems/session/hooks/use-subagent-roster-context";
import { blockingQuestionPending } from "@/systems/session/lib/session-pending-interactions";

import { useSessionPromptDispatch } from "./hooks/use-session-prompt-dispatch";
import { useThinkingGuardElapsed } from "./hooks/use-thinking-guard-elapsed";
import {
  activeReplyHasContent,
  lastSettledTurn,
  type SessionStopFacts,
} from "@/systems/session/lib/session-thread-status";

// Thinking needs nothing from the session resource; a surface without one
// (read-only rows, stories) still reads the pending reply truthfully.
const NO_STATUS_SESSION: SessionWorkingStatusInput["session"] = {
  activity: null,
  pending_interactions: [],
  supervision: null,
};

export type SessionThreadStatusSession = SessionWorkingStatusInput["session"] & SessionStopFacts;

export interface SessionThreadStatusRowProps {
  /** The session resource the status reads activity, signals, decisions and stop facts from. */
  session: SessionThreadStatusSession | null;
  /** The daemon answered the last turn stop with `nothing-in-flight` (US-009.EC-2). */
  stopCompletionNote?: boolean;
  /** The turn is in flight as the thread sees it (daemon or local stream). */
  running: boolean;
  stopping?: boolean;
  liveDataEnabled: boolean;
  reducedMotion: boolean;
}

/**
 * The one status line between the transcript and the composer (S3): the
 * thinking / working / stopped / failed row derived from the session resource
 * and the transcript's own record of the last turn. A turn that went quiet
 * stays on the working row, which adds "quiet for {d}" from the daemon's
 * supervision episode. While a blocking question waits, the agent is stopped on
 * it and the question dock says so, so the row shows nothing; an optional
 * question leaves the working row as it is.
 */
export function SessionThreadStatusRow({
  session,
  running,
  liveDataEnabled,
  reducedMotion,
  stopCompletionNote = false,
  stopping = false,
}: SessionThreadStatusRowProps) {
  const { messages } = useSessionTranscriptThreadState();
  const transport = useSessionTransportState();
  const dispatch = useSessionPromptDispatch();
  const roster = useSessionSubagentRoster();
  const guardElapsed = useThinkingGuardElapsed(running ? dispatch.pendingSinceMs : null);

  const hasContent = activeReplyHasContent(messages);
  // Inside the guard the clock reads the send instant itself (nothing elapsed);
  // past it the guard no longer applies — no wall clock is read during render.
  const sentAtMs = guardElapsed ? null : dispatch.pendingSinceMs;
  const thinking = deriveThinkingState({
    running,
    hasContent,
    failed: false,
    sentAtMs,
    nowMs: sentAtMs ?? 0,
  });
  if (thinking === "pending" && !stopping) return null;
  if (running && !stopping && session && blockingQuestionPending(session)) return null;

  return (
    <SessionThinkingRow
      session={session ?? NO_STATUS_SESSION}
      running={running}
      stopping={stopping}
      thinking={thinking === "thinking"}
      lastTurn={running ? null : lastSettledTurn(messages, session ?? {})}
      liveDataEnabled={liveDataEnabled}
      pausedAtMs={liveDataEnabled ? null : transport.lastLiveAt}
      reducedMotion={reducedMotion}
      stopCompletionNote={stopCompletionNote}
      subagents={roster.rows}
    />
  );
}
