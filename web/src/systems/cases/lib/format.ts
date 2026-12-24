/** Locale formatters for the case screens. Times show in the reader's own time zone. */
import type { Locale } from "@compozy/i18n";

export type CountMessage = (inputs: { count: string }, options: { locale: Locale }) => string;

export const number = (value: number, locale: Locale) =>
  new Intl.NumberFormat(locale).format(value);

export function plural(
  count: number,
  one: CountMessage,
  other: CountMessage,
  locale: Locale
): string {
  const message = new Intl.PluralRules(locale).select(count) === "one" ? one : other;
  return message({ count: number(count, locale) }, { locale });
}

export const clock = (iso: string, locale: Locale) =>
  new Intl.DateTimeFormat(locale, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(
    new Date(iso)
  );

export const clockWithSeconds = (iso: string, locale: Locale) =>
  new Intl.DateTimeFormat(locale, { timeStyle: "medium", hourCycle: "h23" }).format(new Date(iso));

/**
 * Day and month, with the year when it is not the current one. Two different calendar days never get
 * the same text, so callers may compare it.
 */
export function day(iso: string, locale: Locale, now = Date.now()): string {
  const date = new Date(iso);
  const sameYear = date.getFullYear() === new Date(now).getFullYear();
  return new Intl.DateTimeFormat(locale, {
    day: "numeric",
    month: "short",
    year: sameYear ? undefined : "numeric",
  }).format(date);
}

const unit = (value: number, name: "day" | "hour" | "minute" | "second", locale: Locale) =>
  new Intl.NumberFormat(locale, { style: "unit", unit: name, unitDisplay: "narrow" }).format(value);

/** The two largest units: `2d 4h`, `1h 20m`, `8m`. Seconds only below one minute: `12s`. */
export function duration(ms: number, locale: Locale): string {
  const seconds = Math.max(1, Math.round(ms / 1000));
  if (seconds < 60) return unit(seconds, "second", locale);
  const minutes = Math.round(ms / 60_000);
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  const rest = minutes % 60;
  const parts: string[] = [];
  if (days > 0) parts.push(unit(days, "day", locale));
  if (hours > 0) parts.push(unit(hours, "hour", locale));
  if (days === 0 && (rest > 0 || hours === 0)) parts.push(unit(rest, "minute", locale));
  return parts.join(" ");
}

export const list = (items: readonly string[], locale: Locale) =>
  new Intl.ListFormat(locale, { style: "short", type: "unit" }).format(items);

/** Clock time today, the date on another day. */
export function whenText(iso: string, now: number, locale: Locale): string {
  const date = day(iso, locale, now);
  return date === day(new Date(now).toISOString(), locale, now) ? clock(iso, locale) : date;
}
