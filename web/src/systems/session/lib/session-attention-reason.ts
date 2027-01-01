import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
// Why a session reads "Needs attention" (#760). The daemon raises the badge for
// a stop it could not verify (`attention`), for a turn that failed (`attention:
// "turn_failed"`), for a child whose turn ended without delivering (`attention:
// "ended_early"`, #1065), or for supervision evidence it could
// not trust (`internal/session/work_signal_registry.go`): a source that reported
// an explicit blocker (`attention`), went stale (`stale`), or could not be read
// (`unknown`). Both causes already ride on the session payload, so the reason
// is read here, never inferred.

import type { SessionPayload, SessionWorkSignalKind } from "../types";
import { isInterruptedByRestart } from "./session-badge";
import { restartReasonPhrase } from "./session-restart";
import { sessionStopAttention } from "./session-stop-attention";

type AttentionSource = Pick<SessionPayload, "attention" | "state" | "supervision"> &
  Partial<
    Pick<SessionPayload, "returned_from_later_at" | "attention_acknowledged" | "badge" | "restart">
  >;

/** A session the daemon brought back from Later on its return date (issue #1076). */
export const getBackFromLaterReason = m.session_status_back_from_later;

export interface SessionAttentionReason {
  /** One short phrase for the row's secondary line. */
  summary: string;
  /** Every cause, one per line, for the hover title. */
  detail: string;
}

const SIGNAL_NOUN = (locale: Locale): Record<SessionWorkSignalKind, string> => ({
  get agent_progress() {
    return m.session_status_agent_progress({}, { locale });
  },
  get tool_running() {
    return m.session_status_running_tool({}, { locale });
  },
  get active_child() {
    return m.session_status_subagent({}, { locale });
  },
  get loop_run() {
    return m.session_status_loop_run({}, { locale });
  },
  get task_lease() {
    return m.session_status_task_lease({}, { locale });
  },
  get scheduled_wait() {
    return m.session_status_scheduled_wait({}, { locale });
  },
  get active_monitor() {
    return m.session_status_monitor({}, { locale });
  },
  get awaiting_reply() {
    return m.session_status_awaited_reply({}, { locale });
  },
  get held_permission() {
    return m.session_status_pending_permission({}, { locale });
  },
  get held_input() {
    return m.session_status_held_input({}, { locale });
  },
  get provider_quota() {
    return m.session_status_quota_wait({}, { locale });
  },
});

const getStopReason = m.session_status_stop_not_confirmed;

/** The daemon's attention code for a child turn that ended without delivering. */
export const ENDED_EARLY_ATTENTION = "ended_early";

/** The daemon's attention code for a session whose last turn failed. */
export const TURN_FAILED_ATTENTION = "turn_failed";

/** How the last turn ended, when the daemon names it as the cause. */
function turnEndReason(
  { attention, badge, restart }: AttentionSource,
  locale: Locale
): SessionAttentionReason | null {
  if (restart && isInterruptedByRestart({ badge, restart })) {
    const phrase = restartReasonPhrase(restart, locale);
    return { summary: phrase, detail: phrase };
  }
  if (attention === ENDED_EARLY_ATTENTION) {
    return {
      summary: m.session_status_stopped_before_delivering({}, { locale }),
      detail: m.session_status_stopped_before_delivering_no_pull_request_and_nothing(
        {},
        { locale }
      ),
    };
  }
  if (attention === TURN_FAILED_ATTENTION) {
    const failed = m.session_status_turn_failed({}, { locale });
    return { summary: failed, detail: failed };
  }
  return null;
}

/** Whether the daemon names how the last turn ended, so Mark seen can clear it. */
export function namesTurnEnd(session: AttentionSource): boolean {
  return (
    session.attention === ENDED_EARLY_ATTENTION ||
    session.attention === TURN_FAILED_ATTENTION ||
    isInterruptedByRestart(session)
  );
}

function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

function signalNoun(kind: string, locale: Locale): string {
  return SIGNAL_NOUN(locale)[kind as SessionWorkSignalKind] ?? kind.replaceAll("_", " ");
}

type SourceState = NonNullable<SessionPayload["supervision"]>["sources"][number];

function sourceSummary(source: SourceState, locale: Locale): string {
  const noun = signalNoun(source.kind, locale);
  if (source.state === "attention")
    return (
      source.error?.trim() ||
      m.session_status_value_is_blocked({ value: capitalize(noun) }, { locale })
    );
  if (source.state === "stale")
    return m.session_status_value_went_stale({ value: capitalize(noun) }, { locale });
  return m.session_status_cant_check_noun({ noun }, { locale });
}

function sourceDetail(source: SourceState, locale: Locale): string {
  const summary = sourceSummary(source, locale);
  const error = source.error?.trim();
  return source.state !== "attention" && error ? `${summary}: ${error}` : summary;
}

// Explicit blockers first, then stale evidence, then sources that could not be read.
const SOURCE_RANK: Record<string, number> = { attention: 0, stale: 1, unknown: 2 };

/**
 * Why a session needs you, including both causes when a Later return and the
 * end of a turn overlap. Returns `null` when the payload names no cause.
 */
export function sessionAttentionReason(
  session: AttentionSource,
  badge: string,
  locale: Locale = getLocale()
): SessionAttentionReason | null {
  if (session.attention_acknowledged) {
    const summary = m.session_status_answer_pending({}, { locale });
    return { summary, detail: summary };
  }
  const turnEnd = badge === "needs-attention" ? turnEndReason(session, locale) : null;
  if (session.returned_from_later_at) {
    if (turnEnd) {
      return {
        summary: `${getBackFromLaterReason({}, { locale })} (+1)`,
        detail: `${getBackFromLaterReason({}, { locale })}\n${turnEnd.detail}`,
      };
    }
    return {
      summary: getBackFromLaterReason({}, { locale }),
      detail: getBackFromLaterReason({}, { locale }),
    };
  }
  if (badge !== "needs-attention") return null;
  const lines: string[] = [];
  const summaries: string[] = [];
  if (sessionStopAttention(session)) {
    lines.push(getStopReason({}, { locale }));
    summaries.push(getStopReason({}, { locale }));
  } else if (turnEnd) {
    lines.push(turnEnd.detail);
    summaries.push(turnEnd.summary);
  }
  const sources = (session.supervision?.sources ?? [])
    .filter(source => source.state in SOURCE_RANK)
    .sort((a, b) => SOURCE_RANK[a.state]! - SOURCE_RANK[b.state]!);
  for (const source of sources) {
    lines.push(sourceDetail(source, locale));
    summaries.push(sourceSummary(source, locale));
  }
  if (summaries.length === 0) return null;
  const more = summaries.length - 1;
  return {
    summary: more > 0 ? `${summaries[0]} (+${more})` : summaries[0]!,
    detail: lines.join("\n"),
  };
}
