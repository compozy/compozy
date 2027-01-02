import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import * as background from "@compozy/i18n/messages/session_background";
import { localeFormatter } from "@compozy/ui";
import type { AgentInstanceCheckIn, AgentInstancePayload } from "../types";
import { summarizeToolCalls, toolsStatusLabel, unreadSources } from "./agent-check-in-tool-calls";

/** The daemon names the kind of a proposal after its source when the agent gave none. */
const SOURCE_KIND = "source/";

export function proposalKindLabel(kind: string, locale: Locale) {
  if (kind === "stale_sessions") return background.session_background_needs_stale({}, { locale });
  const source = kind.startsWith(SOURCE_KIND) ? kind.slice(SOURCE_KIND.length) : "";
  const words = (source || kind).replaceAll(/[_-]/g, " ");
  return source ? m.agent_editors_routine_source_kind({ source: words }, { locale }) : words;
}

export type DayCell = "quiet" | "told" | "failed" | "next" | "later";

export interface PastCheckIn {
  at: string;
  cell: DayCell;
}

export interface RecentCheckIn {
  key: string;
  time: string;
  title: string;
  description?: string;
  told?: boolean;
  /** The cases its picked proposals work on. */
  cases?: AgentInstanceCheckIn["proposals"]["cases"];
  failed?: boolean;
  /** The audited calls its tools made, for the tools badge and list. */
  toolCalls?: AgentInstanceCheckIn["tool_calls"];
  /** "Tools off" or "Tools unavailable" when the check-in ran without them. */
  tools?: string;
}

export interface CheckInActivity {
  past: readonly PastCheckIn[];
  recent: readonly RecentCheckIn[];
}

/** Every wake reason and check gate, in plain words. */
const REASON = (locale: Locale): Record<string, string> => ({
  get quiet() {
    return m.agent_editors_nothing_new_so_it_didnt_bother_you({}, { locale });
  },
  get digest_empty() {
    return m.agent_editors_nothing_new_so_it_didnt_bother_you({}, { locale });
  },
  get digest_unchanged() {
    return m.agent_editors_nothing_changed_since_last_time({}, { locale });
  },
  get reported() {
    return m.agent_editors_it_told_you_in_its_main_chat({}, { locale });
  },
  get wake_sent() {
    return m.agent_editors_it_told_you_in_its_main_chat({}, { locale });
  },
  get cancelled() {
    return m.agent_editors_this_check_was_stopped({}, { locale });
  },
  get hook_cancelled() {
    return m.agent_editors_a_hook_stopped_this_check({}, { locale });
  },
  get policy_disabled() {
    return m.agent_editors_heartbeat_is_off_in_its_settings({}, { locale });
  },
  get heartbeat_disabled() {
    return m.agent_editors_heartbeat_is_off_in_its_settings({}, { locale });
  },
  get heartbeat_invalid() {
    return m.agent_editors_its_heartbeat_settings_have_a_mistake({}, { locale });
  },
  get heartbeat_no_policy() {
    return m.agent_editors_it_has_no_heartbeat_settings_yet({}, { locale });
  },
  get heartbeat_rate_limited() {
    return m.agent_editors_it_checked_in_very_recently_so_it_waited({}, { locale });
  },
  get heartbeat_no_eligible_session() {
    return m.agent_editors_it_had_no_chat_to_check_in_from({}, { locale });
  },
  get definition_not_always_on() {
    return m.agent_editors_this_agent_is_no_longer_always_on({}, { locale });
  },
  get definition_missing() {
    return m.agent_editors_this_agents_definition_is_gone({}, { locale });
  },
  get no_slot() {
    return m.agent_editors_too_many_checks_were_running_so_this_one({}, { locale });
  },
  get duplicate_suppressed() {
    return m.agent_editors_it_already_told_you_this_recently({}, { locale });
  },
  get triage_unsupported() {
    return m.agent_editors_its_model_cant_run_heartbeats({}, { locale });
  },
  get triage_output_invalid() {
    return m.agent_editors_it_gave_an_answer_it_couldnt_use({}, { locale });
  },
  get triage_timeout() {
    return m.agent_editors_it_ran_out_of_time({}, { locale });
  },
  get triage_interrupted() {
    return m.agent_editors_it_was_interrupted_partway_through({}, { locale });
  },
  get triage_config_unavailable() {
    return m.agent_editors_its_heartbeat_model_or_runtime_options_were_rejected({}, { locale });
  },
  get triage_failed() {
    return m.agent_editors_it_lost_its_connection_partway_through({}, { locale });
  },
  get cooldown_active() {
    return m.agent_editors_it_checked_in_very_recently_so_it_waited({}, { locale });
  },
  get quiet_window() {
    return m.agent_editors_it_was_outside_its_hours({}, { locale });
  },
  get outside_active_days() {
    return m.agent_editors_it_was_outside_its_active_days({}, { locale });
  },
  get daily_budget_paused() {
    return m.agent_editors_paused_on_daily_budget_so_this_check_did({}, { locale });
  },
  get instance_paused() {
    return m.agent_editors_this_agent_is_paused({}, { locale });
  },
  get incomplete_read() {
    return m.agent_editors_required_external_reads_were_incomplete_so_no_absence({}, { locale });
  },
  get scheduled_briefing() {
    return m.agent_editors_sent_a_scheduled_briefing_to_its_main_chat({}, { locale });
  },
  get session_not_found() {
    return m.agent_editors_its_main_chat_is_gone({}, { locale });
  },
  get session_unhealthy() {
    return m.agent_editors_its_main_chat_is_having_trouble({}, { locale });
  },
  get session_not_attachable() {
    return m.agent_editors_it_couldnt_reach_its_main_chat({}, { locale });
  },
  get session_prompt_active() {
    return m.agent_editors_it_was_busy_in_its_main_chat_so({}, { locale });
  },
  get session_prompt_active_race() {
    return m.agent_editors_it_was_busy_in_its_main_chat_so({}, { locale });
  },
  get synthetic_prompt_failed() {
    return m.agent_editors_it_couldnt_reach_its_main_chat({}, { locale });
  },
  get wake_coalesced() {
    return m.agent_editors_it_joined_a_check_that_was_already_running({}, { locale });
  },
  get source_poll_in_flight() {
    return m.agent_editors_a_check_is_already_running({}, { locale });
  },
});

export function checkInReason(reason: string | null | undefined, locale: Locale = getLocale()) {
  return REASON(locale)[reason ?? ""] ?? m.agent_editors_it_skipped_this_one({}, { locale });
}

/** A check-in whose approved writes ran published an activity report, whatever its outcome. */
function changedSomething(checkIn: AgentInstanceCheckIn) {
  const summary = summarizeToolCalls(checkIn.tool_calls ?? []);
  return summary.writes_done + summary.writes_maybe > 0;
}

function isTold(checkIn: AgentInstanceCheckIn) {
  return checkIn.result === "reported" || checkIn.result === "sent" || changedSomething(checkIn);
}

/** The daemon records a quiet result also when a source did not answer: the model saw no items of it. */
const missedSource = (checkIn: AgentInstanceCheckIn) =>
  checkIn.result !== "skipped" && checkIn.sources.some(source => source.error);

function cellOf(checkIn: AgentInstanceCheckIn): DayCell {
  if (checkIn.result === "failed") return "failed";
  if (isTold(checkIn)) return "told";
  return missedSource(checkIn) ? "failed" : "quiet";
}

function isToday(at: string, now: Date) {
  const date = new Date(at);
  return (
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate()
  );
}

const CLOCK = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

export function clockAt(at: string) {
  return CLOCK().format(new Date(at));
}

/** A check-in that used tools, ran without them, or failed read verification keeps its own row. */
function toolFacts(checkIn: AgentInstanceCheckIn, locale: Locale = getLocale()) {
  const calls = checkIn.tool_calls ?? [];
  const tools = toolsStatusLabel(checkIn.tools_status, locale);
  const incomplete =
    checkIn.read_status === "incomplete_read" || (checkIn.unsatisfied_reads?.length ?? 0) > 0;
  return {
    ...(calls.length > 0 ? { toolCalls: calls } : {}),
    ...(tools ? { tools } : {}),
    ...(incomplete ? { incomplete: true } : {}),
  };
}

function single(checkIn: AgentInstanceCheckIn, locale: Locale = getLocale()): RecentCheckIn {
  const { incomplete, ...facts } = toolFacts(checkIn, locale);
  const base = {
    key: checkIn.id,
    time: clockAt(checkIn.created_at),
    ...(checkIn.proposals.cases?.length ? { cases: checkIn.proposals.cases } : {}),
    ...facts,
  };
  const sentence = checkInReason(checkIn.reason, locale);
  if (checkIn.result === "failed" || incomplete) {
    // A configuration diagnostic leads with the advice; the provider's detail follows it.
    const sources = unreadSources(checkIn.unsatisfied_reads ?? [], locale);
    const advice =
      checkIn.reason === "triage_config_unavailable" && checkIn.detail
        ? `${sentence} ${checkIn.detail}`
        : checkIn.detail || sentence;
    const description = sources
      ? m.agent_editors_it_could_not_read_sources({ sources }, { locale })
      : advice;
    const title =
      incomplete || checkIn.reason === "incomplete_read"
        ? m.agent_editors_incomplete_read({}, { locale })
        : m.agent_editors_couldnt_finish({}, { locale });
    return { ...base, title, description, failed: true };
  }
  if (checkIn.reason === "scheduled_briefing") {
    return {
      ...base,
      title: m.agent_editors_briefing_sent({}, { locale }),
      description: checkIn.detail || sentence,
      told: true,
    };
  }
  if (isTold(checkIn)) {
    const description =
      checkIn.detail ||
      (changedSomething(checkIn)
        ? m.agent_editors_it_told_you_what_it_changed({}, { locale })
        : undefined);
    return {
      ...base,
      title: m.agent_editors_told_you_something({}, { locale }),
      description,
      told: true,
    };
  }
  if (missedSource(checkIn)) {
    return {
      ...base,
      title: m.agent_editors_source_not_checked({}, { locale }),
      description: checkIn.detail || sentence,
      failed: true,
    };
  }
  const title =
    checkIn.result === "skipped"
      ? m.agent_editors_skipped({}, { locale })
      : m.agent_editors_all_quiet({}, { locale });
  return { ...base, title, description: checkIn.detail || sentence };
}

/**
 * A heartbeat that the grouped read of the daemon counts, so it has no row of its own. A heartbeat
 * older than the recorded history is in no group, and one that told, failed or used tools stays. The
 * group also counts a failure that never called the model, but only its own row carries the advice.
 */
function isGrouped(checkIn: AgentInstanceCheckIn, historyFrom: string | undefined) {
  if (!historyFrom || Date.parse(checkIn.created_at) < Date.parse(historyFrom)) return false;
  if (checkIn.called_model || cellOf(checkIn) !== "quiet") return false;
  return Object.keys(toolFacts(checkIn)).length === 0;
}

/**
 * Today, oldest first for the strip and newest first for the list. `historyFrom` comes from the
 * grouped read; without it every heartbeat keeps its row.
 */
export function checkInActivity(
  checkIns: readonly AgentInstanceCheckIn[],
  now: Date,
  locale: Locale = getLocale(),
  historyFrom?: string
): CheckInActivity {
  const today = checkIns
    .filter(item => isToday(item.created_at, now))
    .sort((a, b) => b.created_at.localeCompare(a.created_at));
  return {
    past: [...today].reverse().map(item => ({ at: item.created_at, cell: cellOf(item) })),
    recent: today.flatMap(item => (isGrouped(item, historyFrom) ? [] : [single(item, locale)])),
  };
}

/** How the chosen project stands, in the order the page has to say it. */
export type CheckInStanding = "running" | "paused" | "failed" | "slowed" | "off";

const SLOWED_RATIO = 1.5;

/** The real gap after a quiet streak, when the daemon has stretched the schedule. */
export function slowedMinutes(instance: AgentInstancePayload, intervalMinutes: number) {
  if (!instance.quiet_streak || !instance.last_wake_at || !instance.next_wake_at) return null;
  const gap =
    (new Date(instance.next_wake_at).getTime() - new Date(instance.last_wake_at).getTime()) /
    60_000;
  return gap >= intervalMinutes * SLOWED_RATIO ? Math.round(gap) : null;
}

export function checkInStanding(
  instance: AgentInstancePayload,
  intervalMinutes: number
): CheckInStanding {
  if (instance.state === "paused") {
    return instance.pause_reason === "fatigue" ? "failed" : "paused";
  }
  // An instance from before checks existed has no flag, and stays off until it's turned on.
  if (!instance.checks_enabled) return "off";
  return slowedMinutes(instance, intervalMinutes) === null ? "running" : "slowed";
}

export function gapLabel(minutes: number, locale: Locale = getLocale()) {
  if (minutes < 60) return m.agent_editors_minutes_minutes({ minutes }, { locale });
  const hours = Math.round(minutes / 60);
  return hours === 1
    ? m.agent_editors_hour({}, { locale })
    : m.agent_editors_hours_hours({ hours }, { locale });
}
