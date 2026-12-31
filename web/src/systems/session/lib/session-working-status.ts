import { blockingQuestionPending, interactionBlocksAgent } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// The one status line under the transcript (S3 / ADR-006 rule 3 / US-027):
// "Thinking…" until the first content, then "Working for {elapsed} · {activity}"
// from the daemon's durable turn start, still "working" while spawned agents run,
// "· quiet for {d}" when the daemon's hung-turn watchdog saw no work for a while,
// and after the turn a frozen sentence — "Stopped by you after {d}", "Failed
// after {d} · {cause}" — or nothing when it completed (the fold carries "Worked
// for"). Every duration derives from daemon timestamps, never a browser
// stopwatch, so a remount or reconnect recomputes instead of resetting.

import { isSubagentLive } from "../components/subagents/subagent-format";
import type { SubagentView } from "../components/subagents/types";
import type { SessionPayload } from "../types";
import { formatQuietDuration, formatQuietDurationWords } from "./session-quiet-warning";

/** Live "Working for Xs" ladder: seconds under a minute, then `Xm Ys`, then `Xh Ym`. */
export function formatWorkingElapsed(startedAtMs: number, nowMs: number): string {
  const totalSeconds = Math.max(0, Math.floor((nowMs - startedAtMs) / 1000));
  if (totalSeconds < 60) {
    return `${totalSeconds}s`;
  }
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (hours > 0) {
    return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
  }
  return seconds > 0 ? `${minutes}m ${seconds}s` : `${minutes}m`;
}

/** Frozen durations read at least one second so a stop never reads "0s". */
export function formatFrozenDuration(durationMs: number): string {
  return formatWorkingElapsed(0, Math.max(1_000, durationMs));
}

/** How the last settled turn ended, as the transcript records it. */
export type SessionLastTurnCause = "completed" | "stopped" | "steer_fallback" | "failed";

/**
 * Who or what stopped the turn, from the daemon's own records — never a guess.
 * `user` is the only attribution that reads "by you"; an inactivity stop or an
 * escalated close is the daemon's doing and says so.
 */
export type SessionStopAttribution =
  | { kind: "user" }
  /** The agent did not answer the stop; the daemon escalated and verified the close (session-scope). */
  | { kind: "escalated" }
  /** Supervision stopped the session after `noWorkMs` without a work signal (`null` when the episode's start is unknown). */
  | { kind: "inactivity"; noWorkMs: number | null }
  /** CompozyOS stopped the turn to wait for quota. The quota notice and its marker explain it. */
  | { kind: "quota_wait" }
  /** Any other daemon stop (shutdown, timeout, hook…), with its stated detail when there is one. */
  | { kind: "other"; detail: string | null };

export interface SessionLastTurn {
  startedAtMs: number | null;
  endedAtMs: number | null;
  cause: SessionLastTurnCause;
  /** Short cause words for a failed turn ("rate limited"); `null` when the daemon named none. */
  failureCause: string | null;
  /** Present when `cause` is `stopped`. */
  stop?: SessionStopAttribution;
}

/** "no work for 40 minutes" — the supervision episode from its start to the stop, in words. */
export function formatNoWorkDuration(ms: number, locale: Locale): string {
  return formatQuietDurationWords(ms, locale);
}

/** The words after "Stopped after {d} ·" for a stop that was not the operator's; `null` for a plain stop. */
export function stopAttributionDetail(
  stop: SessionStopAttribution,
  locale: Locale = getLocale()
): string | null {
  switch (stop.kind) {
    case "user":
    case "quota_wait":
      return null;
    case "escalated":
      return m.transcript_status_the_agent_didnt_answer_the_stop_so_it({}, { locale });
    case "inactivity":
      return stop.noWorkMs === null
        ? m.transcript_status_no_work_signal_from_the_agent({}, { locale })
        : m.transcript_status_no_work_for_value(
            { value: formatNoWorkDuration(stop.noWorkMs, locale) },
            { locale }
          );
    case "other":
      return stop.detail;
  }
}

export interface SessionWorkingStatusInput {
  session: Pick<SessionPayload, "activity" | "supervision" | "pending_interactions">;
  /** The turn is in flight (daemon activity or thread streaming). */
  running: boolean;
  /** No content has arrived for the in-flight turn yet. */
  thinking: boolean;
  /** The most recent settled turn; `null` when none or unknown. */
  lastTurn: SessionLastTurn | null;
  nowMs: number;
  /** The parent's subagent roster (both origins); live rows count as running agents (S7). */
  subagents?: readonly SubagentView[];
}

/** A reply without a session resource: its status comes from `running` and `thinking` only. */
export const NO_STATUS_SESSION: SessionWorkingStatusInput["session"] = {
  activity: null,
  pending_interactions: [],
  supervision: null,
};

export type SessionWorkingStatus =
  | { kind: "hidden" }
  | { kind: "thinking" }
  | {
      kind: "working";
      /** Durable turn start (`activity.turn_started_at`); `null` shows the verb without a timer. */
      startedAtMs: number | null;
      elapsed: string | null;
      /** "Running shell", "Running 3 tools", "Waiting for your decision", or `null` between tools. */
      activity: string | null;
      /** Live children of this turn; rendered as "N agents running". */
      agentCount: number;
      /**
       * Start of the daemon's quiet episode for this turn
       * (`supervision.quiet_warning.quiet_since`); `null` while the agent works.
       */
      quietSinceMs: number | null;
      /** "12m" since `quietSinceMs` at `nowMs`; rendered as "quiet for 12m". */
      quietFor: string | null;
    }
  | {
      kind: "stopped";
      duration: string;
      /** True only for the operator's own stop: "Stopped by you after". */
      byYou: boolean;
      detail: string | null;
    }
  | { kind: "failed"; duration: string; cause: string | null };

/** A blocking question hides the row while the same turn still counts toward total work. */
export function runningTurnStart(session: Pick<SessionPayload, "activity">, running: boolean) {
  return running ? parseInstant(session.activity?.turn_started_at) : null;
}

function parseInstant(value: string | null | undefined): number | null {
  if (!value) return null;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : null;
}

/**
 * "N agents running" (S7, UT-W10): live roster rows of either origin ∪ the
 * daemon's other `active_child` signals, one per child. A delegated row is its
 * child session; a provider-native row has none and counts by its row id. A
 * subagent child stays an idle session after it settles, so its lingering
 * `active_child` signal is not a running agent once its row is terminal (D-05).
 */
export function runningAgentCount(
  session: SessionWorkingStatusInput["session"],
  subagents: readonly SubagentView[] = []
): number {
  const children = new Set<string>();
  const settledChildren = new Set<string>();
  for (const subagent of subagents) {
    if (isSubagentLive(subagent.status)) children.add(subagent.child_session_id ?? subagent.id);
    else if (subagent.child_session_id) settledChildren.add(subagent.child_session_id);
  }
  let unnamed = 0;
  for (const signal of session.supervision?.work_signals ?? []) {
    if (signal.kind !== "active_child") continue;
    const ref = signal.ref?.trim();
    if (!ref) unnamed += 1;
    else if (!settledChildren.has(ref)) children.add(ref);
  }
  return children.size + unnamed;
}

// The activity segment only speaks for a decision waiting on the operator. The
// running tool (or the parallel count) is owned by the live row in the
// transcript, one line above; repeating it here said the same fact twice.
function currentActivity(
  session: SessionWorkingStatusInput["session"],
  locale: Locale
): string | null {
  return session.pending_interactions.some(interactionBlocksAgent)
    ? m.transcript_status_waiting_for_your_decision({}, { locale })
    : null;
}

export function agentCountLabel(count: number, locale: Locale = getLocale()): string {
  return m.transcript_status_count_detail1_running(
    {
      count,
      detail1:
        count === 1
          ? m.transcript_status_agent({}, { locale })
          : m.transcript_status_agents({}, { locale }),
    },
    { locale }
  );
}

export function deriveWorkingStatus(
  input: SessionWorkingStatusInput,
  locale: Locale = getLocale()
): SessionWorkingStatus {
  const { session, running, thinking, lastTurn, nowMs, subagents } = input;
  if (running && blockingQuestionPending(session)) return { kind: "hidden" };
  if (running) {
    // A reported quiet episode outranks "Thinking": a turn hung before its first
    // token must still say how long it has been quiet.
    const quietSinceMs = parseInstant(session.supervision?.quiet_warning?.quiet_since);
    if (thinking && quietSinceMs === null) return { kind: "thinking" };
    const startedAtMs = runningTurnStart(session, running);
    return {
      kind: "working",
      startedAtMs,
      elapsed: startedAtMs === null ? null : formatWorkingElapsed(startedAtMs, nowMs),
      activity: currentActivity(session, locale),
      agentCount: runningAgentCount(session, subagents),
      quietSinceMs,
      quietFor: quietSinceMs === null ? null : formatQuietDuration(nowMs - quietSinceMs),
    };
  }
  if (!lastTurn || lastTurn.startedAtMs === null || lastTurn.endedAtMs === null) {
    return { kind: "hidden" };
  }
  const duration = formatFrozenDuration(lastTurn.endedAtMs - lastTurn.startedAtMs);
  switch (lastTurn.cause) {
    case "stopped": {
      const stop = lastTurn.stop ?? { kind: "user" as const };
      if (stop.kind === "quota_wait") return { kind: "hidden" };
      const byYou = stop.kind === "user";
      const detail = stopAttributionDetail(stop, locale);
      // The turn's fold already reads "You stopped after …"; the row only
      // speaks when it adds who stopped it or why.
      if (byYou && detail === null) return { kind: "hidden" };
      return { kind: "stopped", duration, byYou, detail };
    }
    case "failed":
      // Same for a failure: the fold says "Failed after …"; the row adds the cause.
      if (lastTurn.failureCause === null) return { kind: "hidden" };
      return { kind: "failed", duration, cause: lastTurn.failureCause };
    default:
      // A completed or steer-replaced turn reads nothing here: the frozen
      // "Worked for" / "Interrupted after" moved to the fold in the transcript.
      return { kind: "hidden" };
  }
}
