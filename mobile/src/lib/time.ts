import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_time";

import { pluralForm } from "./plural";

const MINUTE_MS = 60_000;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;

/** The `year` option of a short date: a reader takes a date without a year for one of this year. */
export function yearUnlessNow(date: Date, now: Date): "numeric" | undefined {
  return date.getFullYear() === now.getFullYear() ? undefined : "numeric";
}

/**
 * Formats the time since `from` as short text: "just now", "4 min ago", "2 h ago", "3 days ago", or
 * a short date after a week. A date of another year shows its year.
 */
export function formatRelativeTime(from: Date, now: Date, locale: Locale): string {
  const elapsed = Math.max(0, now.getTime() - from.getTime());
  if (elapsed < MINUTE_MS) return m.mobile_time_just_now({}, { locale });
  if (elapsed < HOUR_MS) {
    return m.mobile_time_minutes_ago({ count: Math.floor(elapsed / MINUTE_MS) }, { locale });
  }
  if (elapsed < DAY_MS) {
    return m.mobile_time_hours_ago({ count: Math.floor(elapsed / HOUR_MS) }, { locale });
  }
  const days = Math.floor(elapsed / DAY_MS);
  if (days === 1) return m.mobile_time_yesterday({}, { locale });
  if (days < 7) return m.mobile_time_days_ago({ count: days }, { locale });
  return from.toLocaleDateString(locale, {
    month: "short",
    day: "numeric",
    year: yearUnlessNow(from, now),
  });
}

/** The age of a list row in the fewest characters: `now`, `3m`, `2h`, `3d`, `2w`, `4mo`, `1y`. */
export function formatShortTime(from: Date, now: Date, locale: Locale): string {
  const elapsed = Math.max(0, now.getTime() - from.getTime());
  if (elapsed < MINUTE_MS) return m.mobile_time_now({}, { locale });
  if (elapsed < HOUR_MS) {
    return m.mobile_time_short_minutes({ count: Math.floor(elapsed / MINUTE_MS) }, { locale });
  }
  if (elapsed < DAY_MS) {
    return m.mobile_time_short_hours({ count: Math.floor(elapsed / HOUR_MS) }, { locale });
  }
  const days = Math.floor(elapsed / DAY_MS);
  if (days < 7) return m.mobile_time_short_days({ count: days }, { locale });
  if (days < 30) return m.mobile_time_short_weeks({ count: Math.floor(days / 7) }, { locale });
  if (days < 365) {
    const count = Math.floor(days / 30);
    return pluralForm(count, locale) === "one"
      ? m.mobile_time_short_months_one({ count }, { locale })
      : m.mobile_time_short_months_other({ count }, { locale });
  }
  const count = Math.floor(days / 365);
  return pluralForm(count, locale) === "one"
    ? m.mobile_time_short_years_one({ count }, { locale })
    : m.mobile_time_short_years_other({ count }, { locale });
}

/** The length of running work: `42s`, `6m 12s`, `1h 4m`. A zero part drops out. */
export function formatElapsed(ms: number, locale: Locale): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  if (total < 60) return m.mobile_time_elapsed_seconds({ seconds: total }, { locale });
  const seconds = total % 60;
  const wholeMinutes = Math.floor(total / 60);
  if (wholeMinutes < 60) {
    return seconds > 0
      ? m.mobile_time_elapsed_minutes_seconds({ minutes: wholeMinutes, seconds }, { locale })
      : m.mobile_time_elapsed_minutes({ minutes: wholeMinutes }, { locale });
  }
  const hours = Math.floor(wholeMinutes / 60);
  const minutes = wholeMinutes % 60;
  return minutes > 0
    ? m.mobile_time_elapsed_hours_minutes({ hours, minutes }, { locale })
    : m.mobile_time_elapsed_hours({ hours }, { locale });
}
