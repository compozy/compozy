import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { LoaderCircle } from "@compozy/ui/icons";

import { SessionShimmerLabel } from "./session-shimmer-label";
import { SessionSummaryDisclosure } from "./session-summary-disclosure";

import { StateGlyph, TypingDots } from "@compozy/ui";

import { cn } from "@/lib/utils";
import { useSecondClock } from "@/hooks/use-second-clock";
import { formatMessageTimestamp } from "../lib/format-timestamp";
import { formatQuietDuration } from "../lib/session-quiet-warning";
import {
  agentCountLabel,
  deriveWorkingStatus,
  formatWorkingElapsed,
  type SessionLastTurn,
  type SessionWorkingStatus,
  type SessionWorkingStatusInput,
} from "../lib/session-working-status";

export interface SessionThinkingRowProps {
  session: SessionWorkingStatusInput["session"];
  /** The turn is in flight (daemon activity or thread streaming). */
  running: boolean;
  /** Stop requested; no terminal outcome has been confirmed yet. */
  stopping?: boolean;
  /** No content has arrived for the in-flight turn yet. */
  thinking: boolean;
  /** The most recent settled turn, from the transcript. */
  lastTurn: SessionLastTurn | null;
  /** Pauses the 1 Hz clock while the window is not live; the row then says "as of {time}". */
  liveDataEnabled?: boolean;
  /** When the window stopped updating; shown as "as of HH:MM" while paused. */
  pausedAtMs?: number | null;
  /** Reduced motion: no dots, no shimmer — the words carry the state. */
  reducedMotion?: boolean;
  /**
   * The daemon answered the operator's stop with `nothing-in-flight`: the turn
   * had already finished (US-009.EC-2). A faint, transient note; the turn
   * folds normally and nothing reads "canceled".
   */
  stopCompletionNote?: boolean;
  /** The parent's subagent roster: live rows join "N agents running" (S7). */
  subagents?: SessionWorkingStatusInput["subagents"];
}

const ROW_CLASS =
  "flex min-h-transcript-row min-w-0 items-center gap-2 px-1 py-0.5 wrap-anywhere text-transcript-meta text-subtle tabular-nums";

function SessionStatusSeparator() {
  return (
    <span aria-hidden="true" className="px-1.5 text-faint">
      ·
    </span>
  );
}

function WorkingTimer({
  startedAtMs,
  enabled,
  fallback,
}: {
  startedAtMs: number;
  enabled: boolean;
  fallback: string | null;
}) {
  const now = useSecondClock(enabled);
  return (
    <span data-testid="session-working-timer" className="font-medium text-muted-foreground">
      {enabled || fallback === null ? formatWorkingElapsed(startedAtMs, now) : fallback}
    </span>
  );
}

/** "quiet for 12m": the daemon saw no work for this turn since `quietSinceMs`. */
function QuietFor({
  quietSinceMs,
  enabled,
  fallback,
}: {
  quietSinceMs: number;
  enabled: boolean;
  fallback: string | null;
}) {
  const locale = useLocale();

  const now = useSecondClock(enabled);
  return (
    <span data-testid="session-working-quiet" className="shrink-0 whitespace-nowrap">
      {m.transcript_quiet_for({}, { locale })}{" "}
      {enabled || fallback === null ? formatQuietDuration(now - quietSinceMs) : fallback}
    </span>
  );
}

function Dots({ reducedMotion }: { reducedMotion: boolean }) {
  return (
    <span className="flex w-5 shrink-0 justify-center" aria-hidden="true">
      {reducedMotion ? null : (
        <TypingDots className="session-working-dots gap-transcript-meta-gap [&>span]:bg-faint" />
      )}
    </span>
  );
}

/**
 * Keeps elapsed time and agent counts beside an inspectable activity summary. The live region holds
 * only the words of the state: the timers change each second, and a screen reader would read each
 * change.
 */
function WorkingStatusLine({
  status,
  liveDataEnabled,
  pausedAtMs,
  reducedMotion,
  activityDetail,
}: {
  status: Extract<SessionWorkingStatus, { kind: "working" }>;
  liveDataEnabled: boolean;
  pausedAtMs: number | null;
  reducedMotion: boolean;
  activityDetail?: string;
}) {
  const locale = useLocale();

  const asOf =
    !liveDataEnabled && pausedAtMs !== null ? formatMessageTimestamp(pausedAtMs, locale) : null;
  const announced = [
    m.transcript_working({}, { locale }),
    status.quietSinceMs !== null ? m.transcript_quiet({}, { locale }) : null,
    status.activity,
    status.agentCount > 0 ? agentCountLabel(status.agentCount, locale) : null,
  ].filter(Boolean);
  return (
    <div
      data-testid="session-working-row"
      data-status="working"
      data-agents={status.agentCount || undefined}
      className={ROW_CLASS}
    >
      <span className="sr-only" role="status">
        {announced.join(", ")}
      </span>
      <Dots reducedMotion={reducedMotion || !liveDataEnabled} />
      <span className="flex min-w-0 flex-1 flex-wrap items-center gap-y-1">
        <span className="shrink-0 whitespace-nowrap">
          {status.startedAtMs !== null ? (
            <>
              {m.transcript_working_for({}, { locale })}{" "}
              <WorkingTimer
                startedAtMs={status.startedAtMs}
                enabled={liveDataEnabled}
                fallback={status.elapsed}
              />
            </>
          ) : (
            m.transcript_working_2({}, { locale })
          )}
        </span>
        {status.quietSinceMs !== null ? (
          <span className="inline-flex min-w-0 max-w-full items-center">
            <SessionStatusSeparator />
            <QuietFor
              quietSinceMs={status.quietSinceMs}
              enabled={liveDataEnabled}
              fallback={status.quietFor}
            />
          </span>
        ) : null}
        {status.activity ? (
          <span className="inline-flex min-w-0 max-w-full items-center">
            <SessionStatusSeparator />
            <span data-testid="session-working-activity" className="min-w-0 max-w-sm">
              <SessionSummaryDisclosure
                label={m.transcript_activity_details({}, { locale })}
                summary={status.activity}
                detail={activityDetail ?? status.activity}
                className="max-w-full"
              />
            </span>
          </span>
        ) : null}
        {status.agentCount > 0 ? (
          <span className="inline-flex min-w-0 max-w-full items-center">
            <SessionStatusSeparator />
            <span data-testid="session-working-agents" className="shrink-0 whitespace-nowrap">
              {agentCountLabel(status.agentCount, locale)}
            </span>
          </span>
        ) : null}
        {asOf ? (
          <span className="inline-flex min-w-0 max-w-full items-center">
            <SessionStatusSeparator />
            <span data-testid="session-working-as-of" className="shrink-0 whitespace-nowrap">
              {m.transcript_as_of({}, { locale })} {asOf}
            </span>
          </span>
        ) : null}
      </span>
    </div>
  );
}

/** Renders the session status with bounded previews and complete detail access. */
function SessionStatusLine({
  status,
  liveDataEnabled,
  pausedAtMs,
  reducedMotion,
  activityDetail,
}: {
  status: SessionWorkingStatus;
  liveDataEnabled: boolean;
  pausedAtMs: number | null;
  reducedMotion: boolean;
  activityDetail?: string;
}) {
  const locale = useLocale();

  switch (status.kind) {
    case "thinking": {
      // A paused window shows no cadence either: still text, the word carries the state.
      const still = reducedMotion || !liveDataEnabled;
      return (
        <div
          role="status"
          aria-label={m.transcript_agent_is_responding({}, { locale })}
          data-testid="session-thinking-row"
          data-status="thinking"
          className={ROW_CLASS}
        >
          <Dots reducedMotion={still} />
          <SessionShimmerLabel className="font-medium" still={still}>
            {m.transcript_thinking({}, { locale })}
          </SessionShimmerLabel>
        </div>
      );
    }
    case "working":
      return (
        <WorkingStatusLine
          status={status}
          liveDataEnabled={liveDataEnabled}
          pausedAtMs={pausedAtMs}
          reducedMotion={reducedMotion}
          activityDetail={activityDetail}
        />
      );
    case "stopped":
      return (
        <div
          role="status"
          data-testid="session-stopped-row"
          data-status="stopped"
          data-stopped-by={status.byYou ? "you" : "daemon"}
          className={cn(ROW_CLASS, "items-start")}
        >
          <span className="flex h-lh w-5 shrink-0 items-center justify-center">
            <StateGlyph size="sm" state="stopped" />
          </span>
          <span>
            {status.byYou
              ? m.transcript_stopped_by_you_after({}, { locale })
              : m.transcript_stopped_after({}, { locale })}
            <span className="font-medium">{status.duration}</span>
            {status.detail ? (
              <>
                <SessionStatusSeparator />
                {status.detail}
              </>
            ) : null}
          </span>
        </div>
      );
    case "failed":
      return (
        <div
          role="status"
          data-testid="session-failed-row"
          data-status="failed"
          className={cn(ROW_CLASS, "items-start")}
        >
          <span className="flex h-lh w-5 shrink-0 items-center justify-center">
            <StateGlyph size="sm" state="failed" />
          </span>
          <span>
            {m.transcript_failed_after({}, { locale })}{" "}
            <span className="font-medium">{status.duration}</span>
            {status.cause ? (
              <>
                <SessionStatusSeparator />
                {status.cause}
              </>
            ) : null}
          </span>
        </div>
      );
    case "hidden":
      return null;
  }
}

/**
 * `SessionThinkingRow` (S3): the one line that says what the agent is doing
 * right now. "Thinking…" from your send until the first word or tool, then
 * "Working for 2m 14s · Running shell", still working while spawned agents
 * run ("· 2 agents running"), "· quiet for 12m" when the daemon saw no work
 * for the turn in a while, and after a stop a frozen "Stopped by you after
 * 1m 40s" in warning ink — the only tone it wears besides danger for a real
 * failure. A completed turn reads nothing here: its "Worked for" moved to the
 * fold. Elapsed is the daemon's, so it survives a reconnect; a paused window
 * freezes the clock and says "as of HH:MM".
 */
export function SessionThinkingRow({
  session,
  running,
  thinking,
  lastTurn,
  liveDataEnabled = true,
  pausedAtMs = null,
  reducedMotion = false,
  stopCompletionNote = false,
  stopping = false,
  subagents,
}: SessionThinkingRowProps) {
  const locale = useLocale();

  const now = useSecondClock(false);
  const status = deriveWorkingStatus(
    {
      session,
      running,
      thinking,
      lastTurn,
      nowMs: now,
      subagents,
    },
    locale
  );
  if (stopping) {
    return (
      <div role="status" data-testid="session-stopping-row" className={ROW_CLASS}>
        <span className="flex w-5 shrink-0 justify-center">
          <LoaderCircle
            aria-hidden="true"
            className={cn("size-3", !reducedMotion && liveDataEnabled && "animate-spin")}
          />
        </span>
        <span>{m.transcript_stopping({}, { locale })}</span>
      </div>
    );
  }
  if (stopCompletionNote && !running) {
    return (
      <div
        role="status"
        data-testid="session-stop-completion-row"
        data-status="completed"
        className={cn(ROW_CLASS, "ps-transcript-detail-indent text-faint")}
      >
        <span>
          {m.transcript_completed({}, { locale })}
          <SessionStatusSeparator />
          {m.transcript_the_stop_arrived_after_the_turn_finished({}, { locale })}
        </span>
      </div>
    );
  }
  return (
    <SessionStatusLine
      status={status}
      liveDataEnabled={liveDataEnabled}
      pausedAtMs={pausedAtMs}
      reducedMotion={reducedMotion}
      activityDetail={
        session.pending_interactions.length === 0 &&
        (session.supervision?.work_signals.filter(signal => signal.kind === "tool_running")
          .length ?? 0) <= 1
          ? session.activity?.current_tool
          : undefined
      }
    />
  );
}
