import { useLocale } from "@compozy/i18n/react";
import {
  deriveThinkingState,
  SessionThinkingRow,
  type SessionWorkingStatusInput,
  useSessionTranscriptThreadState,
  useSessionTransportState,
} from "@/systems/session";

import { useSessionSubagentRoster } from "@/systems/session/hooks/use-subagent-roster-context";

import { useSessionPromptDispatch } from "./hooks/use-session-prompt-dispatch";
import { useThinkingGuardElapsed } from "./hooks/use-thinking-guard-elapsed";
import {
  activeReplyHasContent,
  lastSettledTurn,
  type SessionStopFacts,
} from "@/systems/session/lib/session-thread-status";
import { NO_STATUS_SESSION } from "@/systems/session/lib/session-working-status";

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
 * supervision episode.
 */
export function SessionThreadStatusRow({
  session,
  running,
  liveDataEnabled,
  reducedMotion,
  stopCompletionNote = false,
  stopping = false,
}: SessionThreadStatusRowProps) {
  const locale = useLocale();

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

  return (
    <SessionThinkingRow
      // A surface without a session (read-only rows, stories) still reads the pending reply truthfully.
      session={session ?? NO_STATUS_SESSION}
      running={running}
      stopping={stopping}
      thinking={thinking === "thinking"}
      lastTurn={running ? null : lastSettledTurn(messages, session ?? {}, locale)}
      liveDataEnabled={liveDataEnabled}
      pausedAtMs={liveDataEnabled ? null : transport.lastLiveAt}
      reducedMotion={reducedMotion}
      stopCompletionNote={stopCompletionNote}
      subagents={roster.rows}
    />
  );
}
