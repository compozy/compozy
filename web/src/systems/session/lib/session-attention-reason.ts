import * as m from "@compozy/i18n/messages/session_status";
// Why a session reads "Needs attention" (#760). The daemon raises the badge for
// a stop it could not verify (`attention`), for a child whose turn ended without
// delivering (`attention: "ended_early"`, #1065), or for supervision evidence it could
// not trust (`internal/session/work_signal_registry.go`): a source that reported
// an explicit blocker (`attention`), went stale (`stale`), or could not be read
// (`unknown`). Both causes already ride on the session payload, so the reason
// is read here, never inferred.

import type { SessionPayload, SessionWorkSignalKind } from "../types";
import { sessionStopAttention } from "./session-stop-attention";

type AttentionSource = Pick<SessionPayload, "attention" | "state" | "supervision"> &
  Partial<Pick<SessionPayload, "returned_from_later_at">>;

/** A session the daemon brought back from Later on its return date (issue #1076). */
export const getBackFromLaterReason = m.session_status_back_from_later;

export interface SessionAttentionReason {
  /** One short phrase for the row's secondary line. */
  summary: string;
  /** Every cause, one per line, for the hover title. */
  detail: string;
}

const SIGNAL_NOUN: Record<SessionWorkSignalKind, string> = {
  get agent_progress() {
    return m.session_status_agent_progress();
  },
  get tool_running() {
    return m.session_status_running_tool();
  },
  get active_child() {
    return m.session_status_subagent();
  },
  get loop_run() {
    return m.session_status_loop_run();
  },
  get task_lease() {
    return m.session_status_task_lease();
  },
  get scheduled_wait() {
    return m.session_status_scheduled_wait();
  },
  get active_monitor() {
    return m.session_status_monitor();
  },
  get awaiting_reply() {
    return m.session_status_awaited_reply();
  },
  get held_permission() {
    return m.session_status_pending_permission();
  },
  get held_input() {
    return m.session_status_held_input();
  },
};

const getStopReason = m.session_status_stop_not_confirmed;

/** The daemon's attention code for a child turn that ended without delivering. */
export const ENDED_EARLY_ATTENTION = "ended_early";

const getEndedEarlyReason = m.session_status_stopped_before_delivering;
const getEndedEarlyDetail = m.session_status_stopped_before_delivering_no_pull_request_and_nothing;

function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function signalNoun(kind: string): string {
  return SIGNAL_NOUN[kind as SessionWorkSignalKind] ?? kind.replaceAll("_", " ");
}

type SourceState = NonNullable<SessionPayload["supervision"]>["sources"][number];

function sourceSummary(source: SourceState): string {
  const noun = signalNoun(source.kind);
  if (source.state === "attention")
    return source.error?.trim() || m.session_status_value_is_blocked({ value: capitalize(noun) });
  if (source.state === "stale")
    return m.session_status_value_went_stale({ value: capitalize(noun) });
  return m.session_status_cant_check_noun({ noun });
}

function sourceDetail(source: SourceState): string {
  const summary = sourceSummary(source);
  const error = source.error?.trim();
  return source.state !== "attention" && error ? `${summary}: ${error}` : summary;
}

// Explicit blockers first, then stale evidence, then sources that could not be read.
const SOURCE_RANK: Record<string, number> = { attention: 0, stale: 1, unknown: 2 };

/**
 * Why a session needs you, including both causes when a Later return and an
 * early stop overlap. Returns `null` when the payload names no cause.
 */
export function sessionAttentionReason(
  session: AttentionSource,
  badge: string
): SessionAttentionReason | null {
  if (session.returned_from_later_at) {
    if (badge === "needs-attention" && session.attention === ENDED_EARLY_ATTENTION) {
      return {
        summary: `${getBackFromLaterReason()} (+1)`,
        detail: `${getBackFromLaterReason()}\n${getEndedEarlyDetail()}`,
      };
    }
    return { summary: getBackFromLaterReason(), detail: getBackFromLaterReason() };
  }
  if (badge !== "needs-attention") return null;
  const lines: string[] = [];
  const summaries: string[] = [];
  if (sessionStopAttention(session)) {
    lines.push(getStopReason());
    summaries.push(getStopReason());
  } else if (session.attention === ENDED_EARLY_ATTENTION) {
    lines.push(getEndedEarlyDetail());
    summaries.push(getEndedEarlyReason());
  }
  const sources = (session.supervision?.sources ?? [])
    .filter(source => source.state in SOURCE_RANK)
    .sort((a, b) => SOURCE_RANK[a.state]! - SOURCE_RANK[b.state]!);
  for (const source of sources) {
    lines.push(sourceDetail(source));
    summaries.push(sourceSummary(source));
  }
  if (summaries.length === 0) return null;
  const more = summaries.length - 1;
  return {
    summary: more > 0 ? `${summaries[0]} (+${more})` : summaries[0]!,
    detail: lines.join("\n"),
  };
}
