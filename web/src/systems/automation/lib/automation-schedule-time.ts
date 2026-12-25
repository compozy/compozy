import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import type { SentenceContext } from "./automation-sentence";
import { formatRelative } from "./cron-engine-presentation";

/** The automation time zone label; the daemon default is UTC. */
export function zoneLabel(ctx: SentenceContext): string {
  return ctx.timeZone?.trim() || "UTC";
}

const ONCE_AT_FORMATTERS = new Map<string, Intl.DateTimeFormat>();

function onceAtFormatter(timeZone: string, locale = getLocale()): Intl.DateTimeFormat {
  const cacheKey = locale + ":" + timeZone;
  let formatter = ONCE_AT_FORMATTERS.get(cacheKey);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat(locale, {
      weekday: "short",
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
      timeZone,
    });
    ONCE_AT_FORMATTERS.set(cacheKey, formatter);
  }
  return formatter;
}

function zonedParts(
  date: Date,
  timeZone: string,
  locale = getLocale()
): Record<string, string> | null {
  let parts: Intl.DateTimeFormatPart[];
  try {
    parts = onceAtFormatter(timeZone, locale).formatToParts(date);
  } catch {
    return null;
  }
  return Object.fromEntries(parts.map(part => [part.type, part.value]));
}

/** `Thu Oct 8, 09:00` in the automation time zone (zone label not included). */
export function formatAbsoluteInZone(
  date: Date,
  ctx: SentenceContext = {},
  locale = getLocale()
): string {
  const part = zonedParts(date, zoneLabel(ctx), locale);
  if (!part) return date.toISOString();
  return m.automation_weekday_month_day_hour_minute(
    {
      weekday: part.weekday,
      month: part.month,
      day: part.day,
      hour: part.hour,
      minute: part.minute,
    },
    { locale }
  );
}

/** `Thu Oct 8 at 09:00 UTC` in the automation time zone. */
export function formatOnceAt(iso: string, ctx: SentenceContext = {}, locale = getLocale()): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const timeZone = zoneLabel(ctx);
  const part = zonedParts(date, timeZone, locale);
  if (!part) return iso;
  return m.automation_weekday_month_day_at_hour_minute_timezone(
    {
      weekday: part.weekday,
      month: part.month,
      day: part.day,
      hour: part.hour,
      minute: part.minute,
      timeZone,
    },
    { locale }
  );
}

export interface AutomationNextRun {
  index: number;
  relative: string;
  /** Date and clock in the zone of the schedule. */
  absolute: string;
  oneTime: boolean;
}

/** The rows of a next-runs list, with each clock in the zone of the schedule. */
export function toNextRuns(
  dates: readonly Date[],
  now: number,
  { timeZone, oneTime = false }: { timeZone?: string; oneTime?: boolean },
  locale = getLocale()
): AutomationNextRun[] {
  return dates.map((date, index) => ({
    index: index + 1,
    relative: formatRelative(date, now, locale),
    absolute: formatAbsoluteInZone(date, { timeZone }, locale),
    oneTime,
  }));
}
