import * as messages from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
/**
 * Pure schedule formatting, interval parsing, and IANA timezone next-N-runs
 * calculation for `SchedulePicker`. Zero network or third-party timezone
 * dependencies — uses `Intl.DateTimeFormat` with module-level caching.
 */

import type { DateTimePickerPreset } from "../components/custom/date-time-picker";
import { formatActiveDaysSummary, type Weekday } from "./active-days";
import {
  buildCronExpression,
  parseCronExpression,
  parseCronFields,
  validateCronExpression,
  type ParsedCronSchedule,
} from "./schedule-cron";
import { computeNextCronRuns, resolveSafeTimezone } from "./schedule-cron-runs";
import { parseTimeValue } from "./time-picker";

export {
  buildCronExpression,
  parseCronExpression,
  validateCronExpression,
  type ParsedCronSchedule,
};

export type ScheduleMode = "cron" | "every" | "at";
export type ScheduleIntervalUnit = "minutes" | "hours" | "days";

export interface ScheduleIntervalParts {
  amount: number;
  unit: ScheduleIntervalUnit;
}

export interface ScheduleTimezoneOption {
  readonly id: string;
  readonly label: string;
}

export interface ScheduleValue {
  mode: ScheduleMode;
  /** Selected weekdays when `mode === "cron"`. */
  days: Weekday[];
  /** 24-hour `"HH:MM"` time of day when `mode === "cron"`. */
  time: string;
  /** Standard 5-field cron expression (`min hour dom month dow`). */
  cronExpr: string;
  /** Interval expression such as `"30m"`, `"2h"`, `"1d"` when `mode === "every"`. */
  interval: string;
  /** One-time execution instant when `mode === "at"`. */
  onceAt: Date | null;
  /** Optional expiration instant after which the schedule stops firing. */
  expiresAt?: Date | null;
  /** IANA timezone identifier (e.g. `"America/Sao_Paulo"`, `"UTC"`). */
  timezone: string;
}

export const DEFAULT_SCHEDULE_INTERVAL_PICKS: readonly string[] = [
  "15m",
  "30m",
  "1h",
  "2h",
  "4h",
  "1d",
];

export const DEFAULT_SCHEDULE_TIMEZONES: readonly ScheduleTimezoneOption[] = [
  { id: "America/Sao_Paulo", label: "America/Sao_Paulo" },
  { id: "America/New_York", label: "America/New_York" },
  { id: "America/Chicago", label: "America/Chicago" },
  { id: "America/Denver", label: "America/Denver" },
  { id: "America/Los_Angeles", label: "America/Los_Angeles" },
  { id: "Europe/London", label: "Europe/London" },
  { id: "Europe/Berlin", label: "Europe/Berlin" },
  { id: "Europe/Paris", label: "Europe/Paris" },
  { id: "Asia/Tokyo", label: "Asia/Tokyo" },
  { id: "Asia/Singapore", label: "Asia/Singapore" },
  { id: "Australia/Sydney", label: "Australia/Sydney" },
  { id: "UTC", label: "UTC" },
];

const INTERVAL_RE = /^(\d+)\s*(m|min|mins|minute|minutes|h|hr|hrs|hour|hours|d|day|days)$/i;

const dateFormatterCache = new Map<string, Intl.DateTimeFormat>();
const clockFormatterCache = new Map<string, Intl.DateTimeFormat>();
const tzNameFormatterCache = new Map<string, Intl.DateTimeFormat>();

function getDateFormatter(timeZone: string, locale: string): Intl.DateTimeFormat {
  const safe = resolveSafeTimezone(timeZone);
  const cacheKey = locale + ":" + safe;
  let cached = dateFormatterCache.get(cacheKey);
  if (!cached) {
    cached = new Intl.DateTimeFormat(locale, {
      timeZone: safe,
      weekday: "short",
      month: "short",
      day: "numeric",
    });
    dateFormatterCache.set(cacheKey, cached);
  }
  return cached;
}

function getClockFormatter(timeZone: string, locale: string): Intl.DateTimeFormat {
  const safe = resolveSafeTimezone(timeZone);
  const cacheKey = locale + ":" + safe;
  let cached = clockFormatterCache.get(cacheKey);
  if (!cached) {
    cached = new Intl.DateTimeFormat(locale, {
      timeZone: safe,
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    });
    clockFormatterCache.set(cacheKey, cached);
  }
  return cached;
}

function getTzNameFormatter(timeZone: string, locale: string): Intl.DateTimeFormat {
  const safe = resolveSafeTimezone(timeZone);
  const cacheKey = locale + ":" + safe;
  let cached = tzNameFormatterCache.get(cacheKey);
  if (!cached) {
    cached = new Intl.DateTimeFormat(locale, {
      timeZone: safe,
      timeZoneName: "short",
    });
    tzNameFormatterCache.set(cacheKey, cached);
  }
  return cached;
}

/** Returns the runtime's local IANA timezone identifier, falling back to `"UTC"`. */
export function getLocalTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/** Formats a `Date` as `"Fri, Dec 18 · 08:00 UTC"` in the specified IANA timezone. */
export function formatScheduleRun(date: Date, timeZone: string, locale = getLocale()): string {
  const safeTz = resolveSafeTimezone(timeZone);
  const datePart = getDateFormatter(safeTz, locale).format(date);
  const clockPart = getClockFormatter(safeTz, locale).format(date).replace(/^24:/, "00:");
  const tzPart =
    getTzNameFormatter(safeTz, locale)
      .formatToParts(date)
      .find(part => part.type === "timeZoneName")?.value ?? safeTz;
  return `${datePart} · ${clockPart} ${tzPart}`;
}

/** Parses an interval string like `"15m"`, `"2h"`, `"3d"`, or `"30 minutes"`. */
export function parseScheduleInterval(interval: string): ScheduleIntervalParts | null {
  const match = INTERVAL_RE.exec(interval.trim());
  if (!match) return null;
  const amount = Number(match[1]);
  if (!Number.isInteger(amount) || amount < 1) return null;
  const rawUnit = match[2]!.toLowerCase();
  if (rawUnit.startsWith("m")) return { amount, unit: "minutes" };
  if (rawUnit.startsWith("h")) return { amount, unit: "hours" };
  return { amount, unit: "days" };
}

/** Formats `{ amount, unit }` into compact interval notation (`"15m"`, `"2h"`, `"1d"`). */
export function formatScheduleInterval(amount: number, unit: ScheduleIntervalUnit): string {
  const safeAmount = Math.max(1, Math.floor(Number.isFinite(amount) ? amount : 1));
  const suffix = unit === "minutes" ? "m" : unit === "hours" ? "h" : "d";
  return `${safeAmount}${suffix}`;
}

/** Computes the next `count` run `Date` instants for `value` in its IANA timezone. */
export function computeNextScheduleRunDates(
  value: ScheduleValue,
  options?: { count?: number; now?: Date }
): Date[] {
  const count = Math.max(0, Math.floor(options?.count ?? 3));
  if (count === 0) return [];
  const now = options?.now ?? new Date();
  const expiresMs =
    value.expiresAt && Number.isFinite(value.expiresAt.getTime())
      ? value.expiresAt.getTime()
      : null;

  if (value.mode === "at") {
    if (!value.onceAt || !Number.isFinite(value.onceAt.getTime())) return [];
    if (expiresMs !== null && value.onceAt.getTime() > expiresMs) return [];
    return [value.onceAt];
  }

  if (value.mode === "every") {
    const parsed = parseScheduleInterval(value.interval);
    if (!parsed) return [];
    const unitMs =
      parsed.unit === "minutes" ? 60_000 : parsed.unit === "hours" ? 3_600_000 : 86_400_000;
    const stepMs = parsed.amount * unitMs;
    const runs: Date[] = [];
    for (let idx = 1; idx <= count; idx += 1) {
      const candidate = new Date(now.getTime() + stepMs * idx);
      if (expiresMs !== null && candidate.getTime() > expiresMs) break;
      runs.push(candidate);
    }
    return runs;
  }

  const runs = computeNextCronRuns(
    value.cronExpr.trim() || buildCronExpression(value.days, value.time),
    { count, now, timeZone: value.timezone }
  );
  return expiresMs === null ? runs : runs.filter(run => run.getTime() <= expiresMs);
}

/** Computes formatted next-N run labels in the schedule's chosen IANA timezone. */
export function computeNextScheduleRuns(
  value: ScheduleValue,
  options?: { count?: number; now?: Date }
): string[] {
  const timeZone = resolveSafeTimezone(value.timezone);
  return computeNextScheduleRunDates(value, options).map(date => formatScheduleRun(date, timeZone));
}

/** Produces a live plain-language summary of a `ScheduleValue`. */
export function describeSchedule(value: ScheduleValue, locale = getLocale()): string {
  if (value.mode === "at") {
    if (!value.onceAt || !Number.isFinite(value.onceAt.getTime())) {
      return messages.ui_pick_a_date_and_time({}, { locale });
    }
    return messages.ui_once(
      { scheduleRun: formatScheduleRun(value.onceAt, value.timezone, locale) },
      { locale }
    );
  }

  if (value.mode === "every") {
    const parsed = parseScheduleInterval(value.interval);
    if (!parsed) {
      return value.interval.trim()
        ? messages.ui_every({ interval: value.interval.trim() }, { locale })
        : messages.ui_set_an_interval({}, { locale });
    }
    if (parsed.amount === 1) {
      if (parsed.unit === "minutes") return messages.ui_every_minute({}, { locale });
      if (parsed.unit === "hours") return messages.ui_every_hour({}, { locale });
      return messages.ui_every_day({}, { locale });
    }
    const unit =
      parsed.unit === "minutes"
        ? messages.ui_interval_minutes({}, { locale })
        : parsed.unit === "days"
          ? messages.ui_interval_days({}, { locale })
          : messages.ui_interval_hours({}, { locale });
    return messages.ui_every_interval(
      { amount: parsed.amount.toLocaleString(locale), unit },
      { locale }
    );
  }

  const trimmedCron = value.cronExpr.trim();
  if (trimmedCron) {
    const simple = parseCronExpression(trimmedCron);
    if (simple) {
      return messages.ui_schedule_at(
        { activeDaysSummary: formatActiveDaysSummary(simple.days, locale), time: simple.time },
        { locale }
      );
    }
    if (parseCronFields(trimmedCron)) {
      return messages.ui_cron({ trimmedCron }, { locale });
    }
    return messages.ui_invalid_cron_expression({}, { locale });
  }

  const parsedTime = parseTimeValue(value.time);
  return messages.ui_schedule_at_time(
    {
      activeDaysSummary: formatActiveDaysSummary(value.days, locale),
      hour: parsedTime.hour,
      minute: parsedTime.minute,
    },
    { locale }
  );
}

/** Default `Once` quick presets: `In 1 hour`, `Today 17:00`, `Tomorrow 09:00`. */
export function createDefaultOncePresets(
  getNow: () => Date = () => new Date(),
  locale = getLocale()
): readonly DateTimePickerPreset[] {
  return [
    {
      label: messages.ui_in_1_hour({}, { locale }),
      value: () => new Date(getNow().getTime() + 60 * 60_000),
    },
    {
      label: messages.ui_today_17_00({}, { locale }),
      value: () => {
        const next = new Date(getNow());
        next.setHours(17, 0, 0, 0);
        return next;
      },
    },
    {
      label: messages.ui_tomorrow_09_00({}, { locale }),
      value: () => {
        const next = new Date(getNow());
        next.setDate(next.getDate() + 1);
        next.setHours(9, 0, 0, 0);
        return next;
      },
    },
  ];
}

/** Default optional expiration presets: `End of week`, `In 30 days`. */
export function createDefaultExpiresPresets(
  getNow: () => Date = () => new Date(),
  locale = getLocale()
): readonly DateTimePickerPreset[] {
  return [
    {
      label: messages.ui_end_of_week({}, { locale }),
      value: () => {
        const next = new Date(getNow());
        const daysUntilSunday = (7 - next.getDay()) % 7;
        next.setDate(next.getDate() + daysUntilSunday);
        next.setHours(23, 59, 0, 0);
        return next;
      },
    },
    {
      label: messages.ui_in_30_days({}, { locale }),
      value: () => {
        const next = new Date(getNow());
        next.setDate(next.getDate() + 30);
        next.setSeconds(0, 0);
        return next;
      },
    },
  ];
}
