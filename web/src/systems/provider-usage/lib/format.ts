import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import type { ProviderUsageAmount, ProviderUsageWindow } from "../types";

const MINUTE_MS = 60_000;
const HOUR_MINUTES = 60;
const DAY_MINUTES = 1_440;
const ABSOLUTE_RESET_AFTER_MS = 7 * 24 * 60 * MINUTE_MS;

const displayFormats = new Map<string, { date: Intl.DateTimeFormat; amount: Intl.NumberFormat }>();
function formats() {
  const locale = getLocale();
  let result = displayFormats.get(locale);
  if (!result) {
    result = {
      date: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }),
      amount: new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }),
    };
    displayFormats.set(locale, result);
  }
  return result;
}

function parseTime(iso: string | null | undefined): number | null {
  if (!iso) return null;
  const parsed = Date.parse(iso);
  return Number.isFinite(parsed) ? parsed : null;
}

/** Whole percent used; below 100 never rounds up into a value that reads exhausted. */
export function formatPercent(usedPercent: number): string {
  const rounded = Math.round(usedPercent);
  return `${usedPercent < 100 ? Math.min(rounded, 99) : rounded}%`;
}

/** Bar fill: the provider may report above 100, the bar stops at full. */
export function clampPercent(usedPercent: number): number {
  return Math.min(100, Math.max(0, usedPercent));
}

function formatDurationMinutes(totalMinutes: number, locale: Locale = getLocale()): string {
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

/**
 * Reset fragment for an absolute reset time, derived from the client clock:
 * "resets in 2d 4h", "Resetting…" once the time has passed (clock skew never
 * yields a negative value), or the date ("Resets Oct 28") beyond a week.
 */
export function formatResetsAt(
  resetsAt: string | null,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const target = parseTime(resetsAt);
  if (target === null) return null;
  const delta = target - now;
  if (delta <= 0) return m.web_core_resetting({}, { locale });
  if (delta > ABSOLUTE_RESET_AFTER_MS)
    return m.web_core_resets_value({ value: String(formats().date.format(target)) }, { locale });
  return m.web_core_resets_in_format_duration_minutes(
    {
      format_duration_minutes: String(formatDurationMinutes(Math.floor(delta / MINUTE_MS), locale)),
    },
    { locale }
  );
}

/**
 * A window's reset fragment: the live countdown when the provider gave a time,
 * otherwise its reset text verbatim, otherwise nothing (no invented countdown).
 */
export function formatWindowReset(
  window: Pick<ProviderUsageWindow, "resets_at" | "reset_text">,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const countdown = formatResetsAt(window.resets_at, now, locale);
  if (countdown !== null) return countdown;
  const text = window.reset_text.trim();
  return text === "" ? null : text;
}

/** "in 4m" style wait used by rate-limit copy; `null` once the time has passed. */
export function formatWaitUntil(
  iso: string | null,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const target = parseTime(iso);
  if (target === null || target <= now) return null;
  return formatDurationMinutes(Math.floor((target - now) / MINUTE_MS), locale);
}

/** "just now", "2 min ago", "3 hours ago", "2 days ago". */
export function formatAgo(
  iso: string | null,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const target = parseTime(iso);
  if (target === null) return null;
  const minutes = Math.floor(Math.max(0, now - target) / MINUTE_MS);
  if (minutes < 1) return m.web_core_just_now({}, { locale });
  if (minutes < HOUR_MINUTES) return m.web_core_minutes_min_ago({ minutes }, { locale });
  const hours = Math.floor(minutes / HOUR_MINUTES);
  if (hours < 24)
    return hours === 1
      ? m.web_core_1_hour_ago({}, { locale })
      : m.web_core_hours_hours_ago({ hours }, { locale });
  const days = Math.floor(hours / 24);
  return days === 1
    ? m.web_core_1_day_ago({}, { locale })
    : m.web_core_days_days_ago({ days }, { locale });
}

/** Header/footer freshness: "Updated 2 min ago". */
export function formatUpdated(
  iso: string | null,
  now: number,
  locale: Locale = getLocale()
): string | null {
  const ago = formatAgo(iso, now, locale);
  return ago === null ? null : m.web_core_updated_ago({ ago }, { locale });
}

const CURRENCY_CODE = /^[A-Z]{3}$/;
const currencyFormats = new Map<string, Intl.NumberFormat | null>();

function currencyFormat(code: string): Intl.NumberFormat | null {
  const locale = getLocale();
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
export function formatAmount(amount: ProviderUsageAmount): string {
  const numeric = Number(amount.value);
  if (!Number.isFinite(numeric)) return `${amount.value} ${amount.unit}`.trim();
  if (CURRENCY_CODE.test(amount.unit)) {
    return currencyFormat(amount.unit)?.format(numeric) ?? `${amount.value} ${amount.unit}`;
  }
  const value = formats().amount.format(numeric);
  return amount.unit === "" ? value : `${value} ${amount.unit}`;
}

/** Calendar date for expiries and measured times ("Oct 28"). */
export function formatShortDate(iso: string | null): string | null {
  const target = parseTime(iso);
  return target === null ? null : formats().date.format(target);
}

export function isOlderThan(iso: string | null, now: number, maxAgeMs: number): boolean {
  const target = parseTime(iso);
  return target === null || now - target > maxAgeMs;
}

export function compareResetsAt(left: string | null, right: string | null): number {
  const a = parseTime(left);
  const b = parseTime(right);
  if (a === b) return 0;
  if (a === null) return 1;
  if (b === null) return -1;
  return a - b;
}

/** Provider plan strings are verbatim ("max_20x"); display them as "Max 20x". */
export function formatPlan(plan: string): string {
  const words = plan.trim().replaceAll(/[_-]+/g, " ");
  return words === "" ? "" : words.charAt(0).toUpperCase() + words.slice(1);
}
