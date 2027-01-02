import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";

import { isSingular } from "@/lib/plural";

import type { RestartCounts, RestartSummary } from "../types";

const DAY_MS = 24 * 60 * 60 * 1_000;

/** What caused the restart, in the words of the person. */
export function restartTitle(restart: RestartSummary, locale: Locale): string {
  switch (restart.kind) {
    case "crash":
      return m.restart_report_crash({}, { locale });
    case "operator_stop":
      return m.restart_report_operator_stop({}, { locale });
    case "system":
      // Without a cause, the daemon has no record of what stopped the process before it.
      return restart.cause
        ? m.restart_report_system({}, { locale })
        : m.restart_report_restarted({}, { locale });
    default:
      if (restart.to_version)
        return m.restart_report_updated({ version: restart.to_version }, { locale });
      return restart.cause === "settings"
        ? m.restart_report_settings({}, { locale })
        : m.restart_report_restarted({}, { locale });
  }
}

/** When the work stopped. A crash can leave only the time of the next start. */
function restartTime(restart: RestartSummary): number | null {
  const at = Date.parse(restart.stopped_at ?? restart.ready_at ?? "");
  return Number.isNaN(at) ? null : at;
}

/** Full days between two dates of the calendar, also across a change of the clock. */
function calendarDaysBetween(fromMs: number, toMs: number): number {
  const day = (ms: number) => {
    const date = new Date(ms);
    return Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());
  };
  return Math.round((day(toMs) - day(fromMs)) / DAY_MS);
}

function dayAndTime(atMs: number, nowMs: number, locale: Locale) {
  const at = new Date(atMs);
  const days = calendarDaysBetween(atMs, nowMs);
  const isRelative = days === 0 || days === 1;
  const isThisYear = at.getFullYear() === new Date(nowMs).getFullYear();
  const date: Intl.DateTimeFormatOptions =
    days > 1 && days < 7
      ? { weekday: "long" }
      : { day: "numeric", month: "long", ...(isThisYear ? {} : { year: "numeric" }) };
  return {
    isRelative,
    day: isRelative
      ? new Intl.RelativeTimeFormat(locale, { numeric: "auto" }).format(-days, "day")
      : at.toLocaleDateString(locale, date),
    time: at.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }),
  };
}

/** The day and the time alone, such as "Yesterday at 09:40". */
export function restartWhenLabel(atMs: number, nowMs: number, locale: Locale): string {
  const { day, time } = dayAndTime(atMs, nowMs, locale);
  const text = m.restart_report_when({ day, time }, { locale });
  return text.charAt(0).toLocaleUpperCase(locale) + text.slice(1);
}

export function restartSummaryWhen(
  restart: RestartSummary,
  nowMs: number,
  locale: Locale
): string | null {
  const at = restartTime(restart);
  return at === null ? null : restartWhenLabel(at, nowMs, locale);
}

/** One sentence with the cause and the time. */
export function restartSentence(restart: RestartSummary, nowMs: number, locale: Locale): string {
  const title = restartTitle(restart, locale);
  const at = restartTime(restart);
  if (at === null) return m.restart_report_sentence({ title }, { locale });
  const { isRelative, day, time } = dayAndTime(at, nowMs, locale);
  const when = isRelative
    ? m.restart_report_when({ day, time }, { locale })
    : m.restart_report_when_on({ day, time }, { locale });
  return m.restart_report_sentence_when({ title, when }, { locale });
}

type CountMessage = (inputs: { count: string }, options: { locale: Locale }) => string;
type CountKey = keyof RestartCounts | "processes";

/** The order is fixed: what needs a person comes first. */
const COUNT_TEXT: readonly [CountKey, one: CountMessage, other: CountMessage][] = [
  ["needs_you", m.restart_report_count_needs_you_one, m.restart_report_count_needs_you_other],
  ["pending", m.restart_report_count_pending_one, m.restart_report_count_pending_other],
  ["continued", m.restart_report_count_continued_one, m.restart_report_count_continued_other],
  ["relaunched", m.restart_report_count_relaunched_one, m.restart_report_count_relaunched_other],
  ["reopened", m.restart_report_count_reopened_one, m.restart_report_count_reopened_other],
  ["ended", m.restart_report_count_ended_one, m.restart_report_count_ended_other],
  ["processes", m.restart_report_count_processes_one, m.restart_report_count_processes_other],
];

/** The counts above zero in one line, such as "1 needs you, 2 continued". */
export function restartCountsLine(
  counts: Readonly<Partial<Record<CountKey, number>>>,
  locale: Locale
): string {
  const parts = COUNT_TEXT.flatMap(([key, one, other]) => {
    const count = counts[key] ?? 0;
    if (count === 0) return [];
    const text = isSingular(count, locale) ? one : other;
    return [text({ count: count.toLocaleString(locale) }, { locale })];
  });
  return parts.length > 0 ? parts.join(", ") : m.restart_report_nothing({}, { locale });
}

/** The sentences of a notice, as the daemon writes them. */
const NOTICE_COUNT_KEY: Readonly<Record<string, keyof RestartCounts>> = {
  "Needs you": "needs_you",
  Continued: "continued",
  Relaunched: "relaunched",
  Reopened: "reopened",
  Ended: "ended",
  Pending: "pending",
};

/** The counts in the body of a notice as one sentence, or null for any other text. */
export function restartNoticeCountsText(body: string, locale: Locale): string | null {
  const counts: Partial<RestartCounts> = {};
  for (const sentence of body.trim().split(/(?<=\.)\s+/u)) {
    const match = /^([A-Z][a-z ]+): (\d+)\.$/u.exec(sentence);
    const key = match?.[1] ? NOTICE_COUNT_KEY[match[1]] : undefined;
    if (!key) return null;
    counts[key] = Number(match?.[2]);
  }
  return `${restartCountsLine(counts, locale)}.`;
}

export function hasRestartCounts(counts: RestartCounts): boolean {
  return Object.values(counts).some(count => count > 0);
}
