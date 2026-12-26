import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { localeFormatter } from "@compozy/ui";
/**
 * Pure proposal snooze preset & validation helpers (US-005).
 *
 * "Later today" targets 17:00 local time and is hidden once local time reaches or passes 17:00
 * so operators never see a stale or past preset. Custom snooze timestamps must be strictly in the
 * future and within 90 days.
 */

export const SNOOZE_MAX_DAYS = 90;
export const SNOOZE_LATER_TODAY_CUTOFF_HOUR = 17;

export type ProposalSnoozePresetId = "1h" | "later_today" | "tomorrow_9am";

export interface ProposalSnoozePreset {
  id: ProposalSnoozePresetId;
  label: string;
  until: Date;
}

/** True while local time is strictly before 17:00 (e.g. 00:05 and 16:59 are true; 17:00 is false). */
export function isLaterTodayAvailable(now: Date = new Date()): boolean {
  return now.getHours() < SNOOZE_LATER_TODAY_CUTOFF_HOUR;
}

/** Snooze quick presets computed from `now` in the operator's local timezone. */
export function buildProposalSnoozePresets(
  now: Date = new Date(),
  locale: Locale = getLocale()
): ProposalSnoozePreset[] {
  const presets: ProposalSnoozePreset[] = [
    {
      id: "1h",
      label: m.agent_editors_in_1_hour({}, { locale }),
      until: new Date(now.getTime() + 60 * 60 * 1000),
    },
  ];
  if (isLaterTodayAvailable(now)) {
    const laterToday = new Date(
      now.getFullYear(),
      now.getMonth(),
      now.getDate(),
      SNOOZE_LATER_TODAY_CUTOFF_HOUR,
      0,
      0,
      0
    );
    if (laterToday.getTime() > now.getTime()) {
      presets.push({
        id: "later_today",
        label: m.agent_editors_later_today({}, { locale }),
        until: laterToday,
      });
    }
  }
  const tomorrowNine = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 9, 0, 0, 0);
  presets.push({
    id: "tomorrow_9am",
    label: m.agent_editors_tomorrow_9_00({}, { locale }),
    until: tomorrowNine,
  });
  return presets;
}

/** Upper bound matching the daemon's 90-day snooze ceiling. */
export function maxSnoozeUntil(now: Date = new Date()): Date {
  return new Date(now.getTime() + SNOOZE_MAX_DAYS * 24 * 60 * 60 * 1000);
}

/** Returns a plain error message when `value` is outside `(now, now + 90d]`, else `null`. */
export function validateCustomSnoozeUntil(
  value: Date | null,
  now: Date = new Date(),
  locale: Locale = getLocale()
): string | null {
  if (!value || Number.isNaN(value.getTime())) {
    return m.agent_editors_pick_a_date_and_time_to_snooze_until({}, { locale });
  }
  if (value.getTime() <= now.getTime()) {
    return m.agent_editors_snooze_time_must_be_in_the_future({}, { locale });
  }
  if (value.getTime() > maxSnoozeUntil(now).getTime()) {
    return m.agent_editors_snooze_time_must_be_within_the_next_snooze(
      {
        snooze_max_days: SNOOZE_MAX_DAYS,
      },
      { locale }
    );
  }
  return null;
}

const CLOCK_FORMAT = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  hourCycle: "h23",
  minute: "2-digit",
});

const DATE_TIME_FORMAT = localeFormatter(Intl.DateTimeFormat, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  hourCycle: "h23",
  minute: "2-digit",
});

function sameCalendarDay(left: Date, right: Date): boolean {
  return (
    left.getFullYear() === right.getFullYear() &&
    left.getMonth() === right.getMonth() &&
    left.getDate() === right.getDate()
  );
}

/** Compact local label for a snoozed proposal's wake time (e.g. "Today 17:00", "Tomorrow 09:00"). */
export function formatSnoozedUntilLabel(
  iso: string | null | undefined,
  now: Date = new Date(),
  locale: Locale = getLocale()
): string {
  if (!iso) return "";
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  if (sameCalendarDay(at, now)) {
    return m.agent_editors_today_value({ value: String(CLOCK_FORMAT().format(at)) }, { locale });
  }
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  if (sameCalendarDay(at, tomorrow)) {
    return m.agent_editors_tomorrow_value({ value: String(CLOCK_FORMAT().format(at)) }, { locale });
  }
  return DATE_TIME_FORMAT().format(at);
}
