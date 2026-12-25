import * as messages from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
/**
 * Pure 5-field cron expression parsing, validation, and weekly round-trip helpers
 * used by `SchedulePicker`.
 */

import {
  ALL_WEEKDAYS,
  WEEKDAY_ITEMS,
  WORK_WEEKDAYS,
  normalizeWeekdays,
  sameWeekdays,
  type Weekday,
} from "./active-days";
import { formatTimeValue, parseTimeValue } from "./time-picker";

export interface ParsedCronSchedule {
  days: Weekday[];
  time: string;
  isSimple: boolean;
}

export interface ParsedCronFields {
  minutes: number[];
  hours: number[];
  daysOfMonth: Set<number>;
  months: Set<number>;
  daysOfWeek: Set<number>;
  domWildcard: boolean;
  dowWildcard: boolean;
}

const JS_DAY_TO_WEEKDAY = new Map<number, Weekday>(
  WEEKDAY_ITEMS.map(item => [item.jsDay, item.key])
);
const WEEKDAY_TO_JS_DAY = new Map<Weekday, number>(
  WEEKDAY_ITEMS.map(item => [item.key, item.jsDay])
);
const CRON_DOW_NAMES: Readonly<Record<string, number>> = {
  sun: 0,
  mon: 1,
  tue: 2,
  wed: 3,
  thu: 4,
  fri: 5,
  sat: 6,
};
const CRON_MONTH_NAMES: Readonly<Record<string, number>> = {
  jan: 1,
  feb: 2,
  mar: 3,
  apr: 4,
  may: 5,
  jun: 6,
  jul: 7,
  aug: 8,
  sep: 9,
  oct: 10,
  nov: 11,
  dec: 12,
};

/** Builds a standard 5-field cron expression from weekdays and `"HH:MM"` time. */
export function buildCronExpression(days: readonly Weekday[], time: string): string {
  const parsed = parseTimeValue(time);
  const normalized = normalizeWeekdays(days);
  const m = parsed.minuteNumber;
  const h = parsed.hourNumber;
  if (normalized.length === 7 || normalized.length === 0) return `${m} ${h} * * *`;
  if (sameWeekdays(normalized, WORK_WEEKDAYS)) return `${m} ${h} * * 1-5`;
  const nums: number[] = [];
  for (const day of normalized) {
    const jsDay = WEEKDAY_TO_JS_DAY.get(day);
    if (jsDay !== undefined) nums.push(jsDay);
  }
  return `${m} ${h} * * ${nums.join(",")}`;
}

/** `?` means "any value", the same as `*`. */
function isCronWildcard(field: string): boolean {
  return field === "*" || field === "?";
}

function parseCronToken(
  token: string,
  min: number,
  max: number,
  names?: Readonly<Record<string, number>>
): number | null {
  const lower = token.trim().toLowerCase();
  if (!lower) return null;
  if (names && lower in names) return names[lower]!;
  if (!/^\d+$/.test(lower)) return null;
  const value = Number(lower);
  if (value < min || value > max) return null;
  return value;
}

function parseCronField(
  field: string,
  min: number,
  max: number,
  names?: Readonly<Record<string, number>>,
  normalizeDow = false
): Set<number> | null {
  const values = new Set<number>();
  const segments = field.trim().split(",");
  if (segments.length === 0) return null;
  const stepMax = normalizeDow ? 6 : max;
  for (const segment of segments) {
    const trimmed = segment.trim();
    if (!trimmed) return null;
    const [rangePart, stepPart, extra] = trimmed.split("/");
    if (extra !== undefined || !rangePart) return null;
    let step = 1;
    if (stepPart !== undefined) {
      if (!/^\d+$/.test(stepPart)) return null;
      step = Number(stepPart);
      if (step < 1) return null;
    }
    if (isCronWildcard(rangePart)) {
      for (let value = min; value <= stepMax; value += step) {
        values.add(normalizeDow && value === 7 ? 0 : value);
      }
      continue;
    }
    const dashParts = rangePart.split("-");
    if (dashParts.length > 2) return null;
    const startRaw = parseCronToken(dashParts[0]!, min, max, names);
    if (startRaw === null) return null;
    if (dashParts.length === 1) {
      const normalizedStart = normalizeDow && startRaw === 7 ? 0 : startRaw;
      if (stepPart !== undefined) {
        for (let value = normalizedStart; value <= stepMax; value += step) {
          values.add(value);
        }
      } else {
        values.add(normalizedStart);
      }
      continue;
    }
    const endRaw = parseCronToken(dashParts[1]!, min, max, names);
    if (endRaw === null) return null;
    const start = normalizeDow && startRaw === 7 ? 0 : startRaw;
    const end = normalizeDow && startRaw === 7 && endRaw === 7 ? 0 : endRaw;
    if (normalizeDow && start > end) {
      const endWrapped = end + 7;
      for (let value = start; value <= endWrapped; value += step) {
        values.add(value % 7);
      }
    } else {
      if (start > end) return null;
      for (let value = start; value <= end; value += step) {
        values.add(normalizeDow && value === 7 ? 0 : value);
      }
    }
  }
  return values.size > 0 ? values : null;
}

/** Parses all 5 standard cron fields (`min hour dom month dow`) into expanded sets. */
export function parseCronFields(expr: string): ParsedCronFields | null {
  const parts = expr.trim().split(/\s+/);
  if (parts.length !== 5) return null;
  const [minPart, hourPart, domPart, monthPart, dowPart] = parts as [
    string,
    string,
    string,
    string,
    string,
  ];
  const minutes = parseCronField(minPart, 0, 59);
  const hours = parseCronField(hourPart, 0, 23);
  const daysOfMonth = parseCronField(domPart, 1, 31);
  const months = parseCronField(monthPart, 1, 12, CRON_MONTH_NAMES);
  const daysOfWeek = parseCronField(dowPart, 0, 7, CRON_DOW_NAMES, true);
  if (!minutes || !hours || !daysOfMonth || !months || !daysOfWeek) return null;
  return {
    minutes: [...minutes].sort((a, b) => a - b),
    hours: [...hours].sort((a, b) => a - b),
    daysOfMonth,
    months,
    daysOfWeek,
    domWildcard: isCronWildcard(domPart),
    dowWildcard: isCronWildcard(dowPart),
  };
}

/** True for a weekday field with a `7` or with a range that wraps the week (`fri-mon`). */
function hasLenientWeekday(field: string): boolean {
  return field.split(",").some(segment => {
    const [range = ""] = segment.split("/");
    const [start, end] = range
      .split("-")
      .map(token => parseCronToken(token, 0, 7, CRON_DOW_NAMES) ?? undefined);
    if (start === 7 || end === 7) return true;
    return start !== undefined && end !== undefined && start > end;
  });
}

/**
 * Rewrites the weekday field for a strict cron parser, which reads Sunday only as `0` and refuses
 * a range that wraps the week: `5-7` and `fri-sun` become `0,5,6`. The days stay the same. An
 * invalid expression and an expression that a strict parser reads already come back unchanged.
 */
export function normalizeCronExpression(expr: string): string {
  const parts = expr.trim().split(/\s+/);
  const weekdays = parts[4];
  if (weekdays === undefined || !hasLenientWeekday(weekdays)) return expr;
  const fields = parseCronFields(expr);
  if (!fields) return expr;
  const days = [...fields.daysOfWeek].sort((a, b) => a - b);
  return [...parts.slice(0, 4), days.join(",")].join(" ");
}

/** Validates a 5-field cron expression, returning `null` when valid or an error message. */
export function validateCronExpression(expr: string, locale = getLocale()): string | null {
  const trimmed = expr.trim();
  if (!trimmed) return messages.ui_enter_a_5_field_cron_expression({}, { locale });
  return parseCronFields(trimmed)
    ? null
    : messages.ui_expected_5_valid_cron_fields_min_hour_dom({}, { locale });
}

/**
 * Parses a 5-field cron expression back into structured `{ days, time, isSimple }`
 * when it represents a weekly fixed-time schedule (e.g. `0 8 * * 1-5`).
 * Returns `null` if invalid or non-weekly (such as step/day-of-month schedules).
 */
export function parseCronExpression(expr: string): ParsedCronSchedule | null {
  const fields = parseCronFields(expr);
  if (!fields) return null;
  const isSimple =
    fields.minutes.length === 1 &&
    fields.hours.length === 1 &&
    fields.domWildcard &&
    fields.months.size === 12;
  if (!isSimple) return null;
  const days: Weekday[] = [];
  if (fields.dowWildcard || fields.daysOfWeek.size === 7) {
    days.push(...ALL_WEEKDAYS);
  } else {
    for (const jsDay of fields.daysOfWeek) {
      const weekday = JS_DAY_TO_WEEKDAY.get(jsDay);
      if (weekday) days.push(weekday);
    }
  }
  return {
    days: normalizeWeekdays(days),
    time: formatTimeValue(fields.hours[0]!, fields.minutes[0]!),
    isSimple: true,
  };
}
