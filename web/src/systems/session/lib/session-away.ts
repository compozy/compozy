import { isDeliveryCheckPayload } from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
import { isSingular } from "@/lib/plural";
import { GOAL_RESULT_REASON } from "./goal-report";
import { isDayReport } from "./session-day-reports";
import { heldPhrase } from "./session-pause";
import { isLostWake, pickedProposal } from "./session-report";

import type { AgentInstanceAway, AgentInstanceReport } from "@/systems/agent";

/** Client-written away lines: counts from the daemon, no model call. */
export type AwayBeat = "quiet" | "reported" | "failed" | "needs-you";

export interface AwayEvent {
  id: string;
  tone: "failed" | "unanswered" | "reported";
  title: string;
  description: string;
  time: string;
}

export interface AwayDigestView {
  firstReportId: string;
  /** Told in the digest, so they don't repeat as cards. What needs you stays out of this set. */
  foldedIds: ReadonlySet<string>;
  headline: string;
  summary: string;
  /** Set when the brake paused it while you were away: the digest says so and offers Resume. */
  paused: boolean;
  stripLabel: string;
  beats: readonly AwayBeat[];
  hours: readonly string[];
  key: readonly { beat: AwayBeat; label: string; count: number }[];
  events: readonly AwayEvent[];
}

/** Below this, the reports read fine as cards; the digest is for a lot having happened. */
const DIGEST_MIN_CHECK_INS = 6;
const SLOT_MS = 15 * 60 * 1000;
const MAX_SLOTS = 48;

const WORDS = [
  m.transcript_status_no,
  m.transcript_status_one,
  m.transcript_status_two,
  m.transcript_status_three,
  m.transcript_status_four,
  m.transcript_status_five,
  m.transcript_status_six,
  m.transcript_status_seven,
  m.transcript_status_eight,
  m.transcript_status_nine,
  m.transcript_status_ten,
  m.transcript_status_eleven,
  m.transcript_status_twelve,
];

export function countWord(count: number, locale: Locale) {
  return WORDS[count]?.({}, { locale }) ?? count.toLocaleString(locale);
}

export function reportClock(iso: string) {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  return `${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")}`;
}

function beatOf(report: AgentInstanceReport): AwayBeat {
  if (report.kind === "proposal") return "needs-you";
  if (
    report.kind === "rotation_deferred" ||
    report.kind === "activity" ||
    report.kind === "scheduled_briefing"
  ) {
    return "reported";
  }
  return "failed";
}

/** A check-in that changed things with its tools (or sent a scheduled briefing). */
function activityEvent(report: AgentInstanceReport, time: string, locale: Locale): AwayEvent {
  if (
    report.kind === "scheduled_briefing" ||
    report.reason === "scheduled_briefing" ||
    report.summary
  ) {
    return {
      id: report.id,
      tone: "reported",
      title: report.summary?.title || m.transcript_status_scheduled_briefing({}, { locale }),
      description:
        report.summary?.body ||
        report.detail ||
        m.transcript_status_a_scheduled_briefing_was_delivered({}, { locale }),
      time,
    };
  }
  const done = report.tool_calls?.writes_done ?? 0;
  const maybe = report.tool_calls?.writes_maybe ?? 0;
  return {
    id: report.id,
    tone: "reported",
    title:
      done === 0
        ? m.transcript_status_a_check_in_may_have_changed_something({}, { locale })
        : m.transcript_status_a_check_in_made_done_detail1(
            {
              done,
              detail1:
                done === 1
                  ? m.transcript_status_change({}, { locale })
                  : m.transcript_status_changes({}, { locale }),
            },
            { locale }
          ),
    description:
      maybe > 0
        ? isSingular(maybe, locale)
          ? m.transcript_status_calls_may_have_changed_something_one({ count: maybe }, { locale })
          : m.transcript_status_calls_may_have_changed_something_other({ count: maybe }, { locale })
        : m.transcript_status_it_used_the_tools_you_approved_for_check({}, { locale }),
    time,
  };
}

function eventOf(report: AgentInstanceReport, locale: Locale): AwayEvent {
  const time = reportClock(report.created_at);
  if (report.kind === "activity" || report.kind === "scheduled_briefing") {
    return activityEvent(report, time, locale);
  }
  if (report.kind === "approval_expired") {
    return {
      id: report.id,
      tone: "unanswered",
      title: m.transcript_status_a_request_went_unanswered({}, { locale }),
      description: expiredLine(report, locale),
      time,
    };
  }
  if (isLostWake(report.kind, report.cause, report.reason)) {
    return {
      id: report.id,
      tone: "failed",
      title: m.transcript_status_a_wake_up_didnt_arrive({}, { locale }),
      description: m.transcript_status_an_update_it_was_waiting_for_never_reached({}, { locale }),
      time,
    };
  }
  if (report.kind === "interrupted") {
    return {
      id: report.id,
      tone: "failed",
      title: m.transcript_status_some_work_stopped({}, { locale }),
      description: m.transcript_status_compozy_os_restarted_while_it_was_waiting_for(
        {},
        { locale }
      ),
      time,
    };
  }
  if (report.kind === "failure" && report.reason === "unattended") {
    return {
      id: report.id,
      tone: "failed",
      title: m.transcript_status_it_paused_until_youre_back({}, { locale }),
      description: m.transcript_status_it_reached_its_limit_of_steps_without_you({}, { locale }),
      time,
    };
  }
  if (report.kind === "failure" && report.reason === "context_exhausted") {
    return {
      id: report.id,
      tone: "failed",
      title: m.transcript_status_it_ran_out_of_room({}, { locale }),
      description: m.transcript_status_the_conversation_is_full_it_continues_in_a({}, { locale }),
      time,
    };
  }
  if (report.kind === "failure") {
    return {
      id: report.id,
      tone: "failed",
      title: m.transcript_status_a_check_didnt_finish({}, { locale }),
      description:
        report.detail || m.transcript_status_it_stopped_before_it_was_done({}, { locale }),
      time,
    };
  }
  return {
    id: report.id,
    tone: "reported",
    title: m.transcript_status_still_in_the_same_conversation({}, { locale }),
    description: m.transcript_status_you_dont_need_to_do_anything({}, { locale }),
    time,
  };
}

function expiredLine({ tool, action, resource }: AgentInstanceReport, locale: Locale) {
  const named = [tool && tool !== "provider" ? tool : "", action].filter(Boolean).join(" ");
  if (named && resource)
    return m.transcript_status_named_for_resource_wasnt_allowed({ named, resource }, { locale });
  const target = named || resource;
  if (target) return m.transcript_status_resource_wasnt_allowed({ resource: target }, { locale });
  return m.transcript_status_it_wasnt_allowed({}, { locale });
}

function hourLabels(start: number, end: number) {
  return [0, 1, 2, 3].map(step =>
    reportClock(new Date(start + ((end - start) * step) / 3).toISOString())
  );
}

/** `null` when the absence was short or empty: the reports stand on their own. */
export function deriveAwayDigest(
  away: AgentInstanceAway,
  agentLabel: string,
  now: number,
  messages: Parameters<typeof pickedProposal>[0] = [],
  /** From the instance read: input held for resume, and whether the brake still holds it. */
  { held = 0, pausedNow = false }: { held?: number; pausedNow?: boolean } = {},
  locale: Locale = getLocale()
): AwayDigestView | null {
  // The daemon checks the delivery of each finished turn. That is not a check-in, and neither is
  // the result of a Goal, which keeps its own card.
  const reports = away.reports
    .filter(report => !isDeliveryCheckPayload(report) && report.reason !== GOAL_RESULT_REASON)
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
  const picked = (report: AgentInstanceReport) =>
    report.kind === "proposal" &&
    Boolean(pickedProposal(messages, report.proposals ?? [], report.created_at));
  const beat = (report: AgentInstanceReport): AwayBeat =>
    picked(report) ? "reported" : beatOf(report);
  const first = reports[0];
  const total = reports.length + away.quiet_check_ins;
  if (!first || total < DIGEST_MIN_CHECK_INS) return null;

  const firstAt = Date.parse(first.created_at);
  const start = Math.min(Date.parse(away.last_seen_at ?? first.created_at), firstAt);
  const slots = Math.min(Math.max(Math.ceil((now - start) / SLOT_MS), 8), MAX_SLOTS);
  const beats: AwayBeat[] = Array.from({ length: slots }, () => "quiet");
  for (const report of reports) {
    const slot = Math.floor(((Date.parse(report.created_at) - start) / (now - start)) * slots);
    beats[Math.min(Math.max(slot, 0), slots - 1)] = beat(report);
  }

  const needing = reports.filter(report => beat(report) === "needs-you");
  const worth = reports.filter(report => beat(report) === "reported");
  const wrong = reports.filter(report => beatOf(report) === "failed");
  // The day card tells its runs, so the digest neither hides the card nor repeats it.
  const told = [...wrong, ...worth]
    .filter(report => !picked(report) && !isDayReport(report))
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
  const hours = Math.floor((now - start) / (60 * 60 * 1000));
  const span =
    hours === 1
      ? m.transcript_status_hour({}, { locale })
      : m.transcript_status_hours({}, { locale });
  const decisions =
    needing.length === 0
      ? m.transcript_status_nothing_for_you_to_decide({}, { locale })
      : m.transcript_status_value_detail1_for_you(
          {
            value: countWord(needing.length, locale).toLowerCase(),
            detail1:
              needing.length === 1
                ? m.transcript_status_decision({}, { locale })
                : m.transcript_status_decisions({}, { locale }),
          },
          { locale }
        );
  const mostlyQuiet = away.quiet_check_ins >= reports.length;
  const lead = mostlyQuiet ? m.transcript_status_quiet({}, { locale }) : "";

  const lastPause = reports
    .filter(report => report.kind === "failure" && report.reason === "unattended")
    .at(-1);
  // Told as a pause only while the brake still holds it; once resumed, it's past.
  const pause = pausedNow ? lastPause : undefined;
  const waiting = heldPhrase(held, locale);
  const headline = pause
    ? m.transcript_status_value_of_work_then_it_paused(
        {
          value:
            hours === 0
              ? m.transcript_status_under_an_hour({}, { locale })
              : `${countWord(hours, locale)} ${span}`,
        },
        { locale }
      )
    : hours === 0
      ? m.transcript_status_under_an_hour_decisions({ decisions }, { locale })
      : `${countWord(hours, locale)} ${lead}${span}, ${decisions}`;
  const checkedIn = mostlyQuiet
    ? m.transcript_status_agent_label_checked_in_total_times_most_had(
        {
          agent_label: agentLabel,
          total,
        },
        { locale }
      )
    : m.transcript_status_agent_label_checked_in_total_times(
        { agent_label: agentLabel, total },
        { locale }
      );
  const summary = pause
    ? m.transcript_status_agent_label_reached_its_limit_at_detail1_detail2(
        {
          agent_label: agentLabel,
          detail1: reportClock(pause.created_at),
          detail2: waiting ? ` ${waiting}.` : "",
        },
        { locale }
      )
    : lastPause
      ? m.transcript_status_checked_in_it_paused_at_detail1_then_you(
          {
            checked_in: checkedIn,
            detail1: reportClock(lastPause.created_at),
          },
          { locale }
        )
      : checkedIn;

  return {
    firstReportId: first.id,
    foldedIds: new Set(told.map(report => report.id)),
    headline,
    summary,
    paused: Boolean(pause),
    stripLabel: m.transcript_status_heartbeats_while_you_were_away(
      {
        needs_you: isSingular(needing.length, locale)
          ? m.transcript_status_heartbeats_need_you_one({ count: needing.length }, { locale })
          : m.transcript_status_heartbeats_need_you_other({ count: needing.length }, { locale }),
        worth_knowing: isSingular(worth.length, locale)
          ? m.transcript_status_heartbeats_worth_knowing_one({ count: worth.length }, { locale })
          : m.transcript_status_heartbeats_worth_knowing_other({ count: worth.length }, { locale }),
        failed: wrong.length,
        quiet: away.quiet_check_ins,
      },
      { locale }
    ),
    beats,
    hours: hourLabels(start, now),
    key: [
      {
        beat: "needs-you",
        label: m.transcript_status_needs_you({}, { locale }),
        count: needing.length,
      },
      {
        beat: "reported",
        label: m.transcript_status_worth_knowing({}, { locale }),
        count: worth.length,
      },
      {
        beat: "failed",
        label: m.transcript_status_went_wrong({}, { locale }),
        count: wrong.length,
      },
      {
        beat: "quiet",
        label: m.transcript_status_nothing_to_report({}, { locale }),
        count: away.quiet_check_ins,
      },
    ],
    events: told.map(item => eventOf(item, locale)),
  };
}
