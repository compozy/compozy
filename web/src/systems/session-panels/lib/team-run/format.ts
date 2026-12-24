/** Plain-language times and counts of the team views. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

const MINUTE_MS = 60_000;

/** `3 h 14 min`. Less than a minute reads as "now". */
export function formatTeamDuration(ms: number, locale: Locale): string {
  const total = Math.max(0, Math.round(ms / MINUTE_MS));
  if (total < 1) return m.swarm_overview_duration_now({}, { locale });
  if (total < 60) return m.swarm_overview_duration_minutes({ minutes: total }, { locale });
  const days = Math.floor(total / 1440);
  const hours = Math.floor((total % 1440) / 60);
  const minutes = total % 60;
  if (days > 0) {
    return hours > 0
      ? m.swarm_overview_duration_days_hours({ days, hours }, { locale })
      : m.swarm_overview_duration_days({ days }, { locale });
  }
  return formatHoursMinutes(hours, minutes, locale);
}

/** The work time of many members can be more than a day, so it stays in hours. */
export function formatTeamHours(ms: number, locale: Locale): string {
  const total = Math.max(0, Math.round(ms / MINUTE_MS));
  if (total < 60) return m.swarm_overview_duration_minutes({ minutes: total }, { locale });
  return formatHoursMinutes(Math.floor(total / 60), total % 60, locale);
}

function formatHoursMinutes(hours: number, minutes: number, locale: Locale): string {
  return minutes > 0
    ? m.swarm_overview_duration_hours_minutes({ hours, minutes }, { locale })
    : m.swarm_overview_duration_hours({ hours }, { locale });
}

const clocks = new Map<Locale, Intl.DateTimeFormat>();
const tokenFormats = new Map<Locale, Intl.NumberFormat>();

/** `HH:MM` in the time zone of the operator. */
export function formatTeamClock(at: number, locale: Locale): string {
  let format = clocks.get(locale);
  if (!format) {
    format = new Intl.DateTimeFormat(locale, {
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    });
    clocks.set(locale, format);
  }
  return format.format(at);
}

/** A compact count, such as `241M`. */
export function formatTeamTokens(tokens: number, locale: Locale): string {
  let format = tokenFormats.get(locale);
  if (!format) {
    format = new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 });
    tokenFormats.set(locale, format);
  }
  return format.format(tokens);
}

const lists = new Map<Locale, Intl.ListFormat>();

/** `a, b and c` in the language of the operator. */
export function formatTeamList(names: readonly string[], locale: Locale): string {
  let format = lists.get(locale);
  if (!format) {
    format = new Intl.ListFormat(locale, { type: "conjunction" });
    lists.set(locale, format);
  }
  return format.format(names);
}

/** `1 member` or `3 members`. */
export function memberCount(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_overview_one_member({}, { locale })
    : m.swarm_overview_members({ count: count.toLocaleString(locale) }, { locale });
}
