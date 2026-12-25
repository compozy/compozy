import * as messages from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
/**
 * Pure 5-field cron expression parsing, validation, and weekly round-trip helpers
 * used by `SchedulePicker`. The grammar is the grammar of the daemon (the standard
 * parser of robfig/cron v3), so a client accepts and refuses the same expressions.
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
  /** The day of the month is open (`*` or `?`), so it does not select days on its own. */
  domWildcard: boolean;
  /** The weekday is open (`*` or `?`), so it does not select days on its own. */
  dowWildcard: boolean;
}

interface CronFieldBounds {
  readonly min: number;
  readonly max: number;
  readonly names?: ReadonlyMap<string, number>;
}

interface CronFieldValues {
  readonly values: Set<number>;
  readonly wildcard: boolean;
}

const JS_DAY_TO_WEEKDAY = new Map<number, Weekday>(
  WEEKDAY_ITEMS.map(item => [item.jsDay, item.key])
);
const WEEKDAY_TO_JS_DAY = new Map<Weekday, number>(
  WEEKDAY_ITEMS.map(item => [item.key, item.jsDay])
);
const MINUTE_BOUNDS: CronFieldBounds = { min: 0, max: 59 };
const HOUR_BOUNDS: CronFieldBounds = { min: 0, max: 23 };
const DAY_OF_MONTH_BOUNDS: CronFieldBounds = { min: 1, max: 31 };
const MONTH_BOUNDS: CronFieldBounds = {
  min: 1,
  max: 12,
  names: new Map([
    ["jan", 1],
    ["feb", 2],
    ["mar", 3],
    ["apr", 4],
    ["may", 5],
    ["jun", 6],
    ["jul", 7],
    ["aug", 8],
    ["sep", 9],
    ["oct", 10],
    ["nov", 11],
    ["dec", 12],
  ]),
};
const DAY_OF_WEEK_BOUNDS: CronFieldBounds = {
  min: 0,
  max: 6,
  names: new Map([
    ["sun", 0],
    ["mon", 1],
    ["tue", 2],
    ["wed", 3],
    ["thu", 4],
    ["fri", 5],
    ["sat", 6],
  ]),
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

function parseCronInteger(token: string): number | null {
  if (!/^\+?\d+$/.test(token)) return null;
  const value = Number(token);
  return Number.isSafeInteger(value) ? value : null;
}

function parseCronValue(token: string, bounds: CronFieldBounds): number | null {
  return bounds.names?.get(token.toLowerCase()) ?? parseCronInteger(token);
}

/** Parses one list item: `*`, `?`, `5`, `1-5`, `MON-FRI`, or one of these with `/step`. */
function parseCronRange(item: string, bounds: CronFieldBounds): CronFieldValues | null {
  const [range = "", stepText, ...extraSteps] = item.split("/");
  const [low = "", high, ...extraBounds] = range.split("-");
  const step = stepText === undefined ? 1 : parseCronInteger(stepText);
  if (extraSteps.length > 0 || step === null || step < 1) return null;

  const open = low === "*" || low === "?";
  if (!open && extraBounds.length > 0) return null;
  const start = open ? bounds.min : parseCronValue(low, bounds);
  if (start === null) return null;
  let end: number | null = start;
  if (open || (high === undefined && stepText !== undefined)) end = bounds.max;
  else if (high !== undefined) end = parseCronValue(high, bounds);
  if (end === null || start < bounds.min || end > bounds.max || start > end) return null;

  const values = new Set<number>();
  for (let value = start; value <= end; value += step) values.add(value);
  return { values, wildcard: open && step === 1 };
}

function parseCronField(field: string, bounds: CronFieldBounds): CronFieldValues | null {
  const values = new Set<number>();
  let wildcard = false;
  for (const item of field.split(",")) {
    if (item === "") continue;
    const range = parseCronRange(item, bounds);
    if (!range) return null;
    for (const value of range.values) values.add(value);
    wildcard ||= range.wildcard;
  }
  return values.size > 0 ? { values, wildcard } : null;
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
  const minutes = parseCronField(minPart, MINUTE_BOUNDS);
  const hours = parseCronField(hourPart, HOUR_BOUNDS);
  const daysOfMonth = parseCronField(domPart, DAY_OF_MONTH_BOUNDS);
  const months = parseCronField(monthPart, MONTH_BOUNDS);
  const daysOfWeek = parseCronField(dowPart, DAY_OF_WEEK_BOUNDS);
  if (!minutes || !hours || !daysOfMonth || !months || !daysOfWeek) return null;
  return {
    minutes: [...minutes.values].sort((a, b) => a - b),
    hours: [...hours.values].sort((a, b) => a - b),
    daysOfMonth: daysOfMonth.values,
    months: months.values,
    daysOfWeek: daysOfWeek.values,
    domWildcard: daysOfMonth.wildcard,
    dowWildcard: daysOfWeek.wildcard,
  };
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
