import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { localeFormatter } from "@compozy/ui";
import type { ProviderUsageAmount } from "../types";

const MINUTE_MS = 60_000;
const HOUR_MINUTES = 60;
const DAY_MINUTES = 1_440;

const shortDate = localeFormatter(Intl.DateTimeFormat, { month: "short", day: "numeric" });
const clock = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const plainAmount = localeFormatter(Intl.NumberFormat, { maximumFractionDigits: 2 });

export function parseTime(iso: string | null | undefined): number | null {
  if (!iso) return null;
  const parsed = Date.parse(iso);
  return Number.isFinite(parsed) ? parsed : null;
}

/** "41m", "2h 10m", "3d 1h". */
export function formatDuration(totalMinutes: number, locale: Locale = getLocale()): string {
  if (totalMinutes >= DAY_MINUTES) {
    const days = Math.floor(totalMinutes / DAY_MINUTES);
    const hours = Math.floor((totalMinutes % DAY_MINUTES) / HOUR_MINUTES);
    return hours > 0
      ? m.web_core_days_d_hours_h({ days, hours }, { locale })
      : m.web_core_days_d({ days }, { locale });
  }
  if (totalMinutes >= HOUR_MINUTES) {
    const hours = Math.floor(totalMinutes / HOUR_MINUTES);
    const minutes = totalMinutes % HOUR_MINUTES;
    return minutes > 0
      ? m.web_core_hours_h_minutes_m({ hours, minutes }, { locale })
      : m.web_core_hours_h({ hours }, { locale });
  }
  return totalMinutes < 1
    ? m.web_core_1m({}, { locale })
    : m.web_core_total_minutes_m({ total_minutes: totalMinutes }, { locale });
}

/** The time that is left until `at`; `null` once it has passed. */
export function formatWait(
  at: number | null,
  now: number,
  locale: Locale = getLocale()
): string | null {
  if (at === null || at <= now) return null;
  return formatDuration(Math.floor((at - now) / MINUTE_MS), locale);
}

/** A reset as a time, or in the provider's own words when it gives no time. */
interface ReportedReset {
  resetsAt: number | null;
  resetText: string;
}

/**
 * A reset for the narrow end of a row: "2h 10m", "Resetting…" once the time has passed (clock
 * skew never yields a negative value), else the provider's words or "No reset time".
 */
export function formatResetWait(
  { resetsAt, resetText }: ReportedReset,
  now: number,
  locale: Locale = getLocale()
): string {
  if (resetsAt === null) return resetText || m.web_core_usage_no_reset_time({}, { locale });
  return formatWait(resetsAt, now, locale) ?? m.web_core_resetting({}, { locale });
}

/** "resets in 2h 10m" or the provider's words, for an accessible name; nothing without both. */
export function formatResetsIn(
  { resetsAt, resetText }: ReportedReset,
  now: number,
  locale: Locale = getLocale()
): string | null {
  if (resetsAt === null) return resetText || null;
  const wait = formatWait(resetsAt, now, locale);
  return wait === null
    ? m.web_core_resetting({}, { locale })
    : m.web_core_resets_in_format_duration_minutes({ format_duration_minutes: wait }, { locale });
}

/** "Resets in 2h 10m" as a line of its own; the provider's words stand in for a missing time. */
export function formatResetLine(
  reset: ReportedReset,
  now: number,
  locale: Locale = getLocale()
): string {
  const wait = formatWait(reset.resetsAt, now, locale);
  return wait === null
    ? formatResetWait(reset, now, locale)
    : m.web_core_usage_resets_in({ wait }, { locale });
}

export function formatClock(at: number, locale: Locale = getLocale()): string {
  return clock(locale).format(at);
}

export function formatDay(at: number, locale: Locale = getLocale()): string {
  return shortDate(locale).format(at);
}

function isSameDay(at: number, now: number): boolean {
  return new Date(at).toDateString() === new Date(now).toDateString();
}

/** "Read at 16:10", or "Read on Jan 2 at 12:41": the age of a number that is not current. */
export function formatReadAt(at: number, now: number, locale: Locale = getLocale()): string {
  const time = formatClock(at, locale);
  return isSameDay(at, now)
    ? m.web_core_usage_read_at({ time }, { locale })
    : m.web_core_usage_read_on_day({ day: formatDay(at, locale), time }, { locale });
}

/** "Today at 16:10", or "Jan 2 at 12:41". */
export function formatMoment(at: number, now: number, locale: Locale = getLocale()): string {
  const time = formatClock(at, locale);
  return isSameDay(at, now)
    ? m.web_core_usage_today_at({ time }, { locale })
    : m.web_core_usage_day_at({ day: formatDay(at, locale), time }, { locale });
}

/** When a limit comes back, as a date: the provider's own words stand in for a missing time. */
export function formatResetMoment(
  { resetsAt, resetText }: ReportedReset,
  now: number,
  locale: Locale = getLocale()
): string {
  if (resetsAt === null) return resetText || m.web_core_usage_no_reset_time({}, { locale });
  return resetsAt <= now
    ? m.web_core_resetting({}, { locale })
    : formatMoment(resetsAt, now, locale);
}

const CURRENCY_CODE = /^[A-Z]{3}$/;
const currencyFormats = new Map<string, Intl.NumberFormat | null>();

function currencyFormat(code: string, locale: Locale): Intl.NumberFormat | null {
  const key = locale + ":" + code;
  let format = currencyFormats.get(key);
  if (format === undefined) {
    try {
      format = new Intl.NumberFormat(locale, { style: "currency", currency: code });
    } catch {
      format = null;
    }
    currencyFormats.set(key, format);
  }
  return format;
}

/**
 * An amount in its native unit: ISO currencies render as money ("$12.40"),
 * everything else keeps its unit ("120 credits"). Amounts are never converted
 * or summed across units.
 */
export function formatAmount(amount: ProviderUsageAmount, locale: Locale = getLocale()): string {
  const numeric = Number(amount.value);
  if (!Number.isFinite(numeric)) return `${amount.value} ${amount.unit}`.trim();
  if (CURRENCY_CODE.test(amount.unit)) {
    return currencyFormat(amount.unit, locale)?.format(numeric) ?? `${amount.value} ${amount.unit}`;
  }
  const value = plainAmount(locale).format(numeric);
  return amount.unit === "" ? value : `${value} ${amount.unit}`;
}

/** "$8.10 left", for a provider that sells credit and not a quota. */
export function formatAmountLeft(
  amount: ProviderUsageAmount,
  locale: Locale = getLocale()
): string {
  return m.web_core_usage_left({ value: formatAmount(amount, locale) }, { locale });
}

/** Calendar date for an expiry ("Oct 28"). */
export function formatShortDate(iso: string | null, locale: Locale = getLocale()): string | null {
  const target = parseTime(iso);
  return target === null ? null : formatDay(target, locale);
}

export function isOlderThan(iso: string | null, now: number, maxAgeMs: number): boolean {
  const target = parseTime(iso);
  return target === null || now - target > maxAgeMs;
}

/** Provider plan strings are verbatim ("max_20x"); display them as "Max 20x". */
export function formatPlan(plan: string): string {
  const words = plan.trim().replaceAll(/[_-]+/g, " ");
  return words === "" ? "" : words.charAt(0).toUpperCase() + words.slice(1);
}
