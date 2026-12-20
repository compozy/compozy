import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import type { SessionGoalSnapshot, SessionUsagePayload } from "../types";
import {
  agentCountLabel,
  formatFrozenDuration,
  formatWorkingElapsed,
  type SessionLastTurn,
  type SessionWorkingStatus,
} from "./session-working-status";

/** Rows of the Activity section; a field is absent when the client has no such signal. */
export interface SessionActivityView {
  status?: string;
  totalWork?: string;
  agents?: string;
  tools?: string;
  thoughts?: string;
  queued?: string;
  goal?: string;
  warning?: string;
}

export function describeTotalWork(
  work: SessionUsagePayload["work_time"],
  currentTurnId: string | undefined,
  startedAtMs: number | null,
  nowMs: number,
  locale: Locale = getLocale()
): string | undefined {
  if (!work) return undefined;
  const live =
    !!currentTurnId && startedAtMs !== null && currentTurnId !== work.last_completed_turn_id;
  const duration =
    work.active_duration_ms + (live ? Math.max(0, nowMs - (startedAtMs ?? nowMs)) : 0);
  const turns = work.turn_count + (live ? 1 : 0);
  if (turns === 0) return undefined;
  return m.transcript_status_total_work_duration_across_turns_turn_suffix(
    {
      duration: formatWorkingElapsed(0, duration),
      turns: turns.toLocaleString(getLocale()),
      suffix: turns === 1 ? "" : "s",
    },
    { locale }
  );
}

/** "Working for 49m 20s · Running shell" · "Stopped by you after 1h 12m" · "Worked for 4m 12s". */
export function describeActivityStatus(
  status: SessionWorkingStatus,
  lastTurn: SessionLastTurn | null,
  locale: Locale = getLocale()
): string | undefined {
  switch (status.kind) {
    case "working":
      return `${status.elapsed ? m.transcript_status_working_for_elapsed({ elapsed: status.elapsed }, { locale }) : m.transcript_status_working({}, { locale })}${status.activity ? ` · ${status.activity}` : ""}`;
    case "stopped":
      return m.transcript_status_stopped_actor_after_duration_detail(
        {
          actor: status.byYou ? m.transcript_status_by_you({}, { locale }) : "",
          duration: status.duration,
          detail: status.detail ? ` · ${status.detail}` : "",
        },
        { locale }
      );
    case "failed":
      return m.transcript_status_failed_after_duration_detail1(
        {
          duration: status.duration,
          detail1: status.cause ? ` · ${status.cause}` : "",
        },
        { locale }
      );
    case "hidden":
      return lastTurn?.startedAtMs != null && lastTurn.endedAtMs != null
        ? m.transcript_status_worked_for_value(
            {
              value: formatFrozenDuration(lastTurn.endedAtMs - lastTurn.startedAtMs),
            },
            { locale }
          )
        : undefined;
    default:
      return undefined;
  }
}

function countLabel(count: number, noun: string): string | undefined {
  return count > 0 ? `${count} ${noun}${count === 1 ? "" : "s"}` : undefined;
}

export interface SessionActivityInput {
  status: SessionWorkingStatus;
  lastTurn: SessionLastTurn | null;
  toolCount: number;
  thoughts: number;
  warning: string | undefined;
  queued: number | undefined;
  goal: SessionGoalSnapshot | null;
  /** A stopped session has no queue and no live goal to report. */
  stopped: boolean;
}

export function deriveSessionActivityView(
  input: SessionActivityInput,
  locale: Locale = getLocale()
): SessionActivityView {
  const { status, queued, goal, stopped } = input;
  return {
    status: describeActivityStatus(status, input.lastTurn, locale),
    agents:
      status.kind === "working" && status.agentCount > 0
        ? agentCountLabel(status.agentCount, locale)
        : undefined,
    tools: countLabel(input.toolCount, m.transcript_status_tool({}, { locale })),
    thoughts: countLabel(input.thoughts, m.transcript_status_thought({}, { locale })),
    queued:
      queued != null && queued > 0 && !stopped
        ? m.transcript_status_queued_queued({ queued }, { locale })
        : undefined,
    goal:
      goal && !stopped
        ? m.transcript_status_goal_turn_turns_used_turn_limit_status(
            {
              turns_used: goal.turns_used,
              turn_limit: goal.turn_limit,
              status: goal.status,
            },
            { locale }
          )
        : undefined,
    warning: input.warning,
  };
}
