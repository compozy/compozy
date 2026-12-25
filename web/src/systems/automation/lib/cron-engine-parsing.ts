import { parseCronFields, type ParsedCronFields } from "@compozy/ui/lib/schedule-cron";

const DAY_MS = 86_400_000;

export type CronFrequency = "minutes" | "hourly" | "daily" | "weekly" | "monthly" | "custom";

/** Friendly builder model layered over the raw five-field cron expression. */
export interface CronModel {
  frequency: CronFrequency;
  everyMinutes: number;
  hourlyMinute: number;
  hour: number;
  minute: number;
  weekdays: number[];
  monthDay: number;
}

/** A cron expression that the friendly builder can show. */
export type DecodedCron =
  | { frequency: "minutes"; everyMinutes: number }
  | { frequency: "hourly"; hourlyMinute: number }
  | { frequency: "daily"; hour: number; minute: number }
  | { frequency: "weekly"; hour: number; minute: number; weekdays: number[] }
  | { frequency: "monthly"; hour: number; minute: number; monthDay: number };

const DEFAULT_CRON_MODEL: CronModel = {
  frequency: "daily",
  everyMinutes: 15,
  hourlyMinute: 0,
  hour: 9,
  minute: 0,
  weekdays: [1, 2, 3, 4, 5],
  monthDay: 1,
};

export function fullCronModel(partial?: Partial<CronModel>): CronModel {
  return {
    ...DEFAULT_CRON_MODEL,
    ...partial,
    weekdays: partial?.weekdays ? [...partial.weekdays] : [...DEFAULT_CRON_MODEL.weekdays],
  };
}

export function pad2(value: number): string {
  return String(value).padStart(2, "0");
}

/** True when the daemon accepts the five-field expression. */
export function isValidCron(expr: string): boolean {
  return parseCronFields(expr) !== null;
}

/** The daemon reads the two day fields as "or" unless one of them is open. */
function runsEveryDay(fields: ParsedCronFields): boolean {
  const everyMonthDay = fields.daysOfMonth.size === 31;
  const everyWeekday = fields.daysOfWeek.size === 7;
  return fields.domWildcard || fields.dowWildcard
    ? everyMonthDay && everyWeekday
    : everyMonthDay || everyWeekday;
}

/**
 * Reads the `N` of `*\/N` back from its minutes, or `null` for other lists. The minutes start
 * again at each hour, so only a divisor of 60 runs every `N` minutes.
 */
function minuteStep(minutes: readonly number[]): number | null {
  const step = minutes[1];
  if (step === undefined || minutes.length * step !== 60) return null;
  return minutes.every((minute, index) => minute === index * step) ? step : null;
}

/** Reverse a cron string into the friendly builder model, or `null` for custom shapes. */
export function decodeCron(expr: string): DecodedCron | null {
  const fields = parseCronFields(expr);
  if (!fields || fields.months.size !== 12) return null;
  const everyDay = runsEveryDay(fields);
  const [minute] = fields.minutes;
  const [hour] = fields.hours;

  if (everyDay && fields.hours.length === 24) {
    const everyMinutes = minuteStep(fields.minutes);
    if (everyMinutes !== null) return { frequency: "minutes", everyMinutes };
    return fields.minutes.length === 1 ? { frequency: "hourly", hourlyMinute: minute } : null;
  }
  if (fields.minutes.length !== 1 || fields.hours.length !== 1) return null;
  if (everyDay) return { frequency: "daily", hour, minute };
  if (fields.domWildcard) {
    const weekdays = [...fields.daysOfWeek].sort((left, right) => left - right);
    return { frequency: "weekly", hour, minute, weekdays };
  }
  const [monthDay] = fields.daysOfMonth;
  return fields.dowWildcard && fields.daysOfMonth.size === 1
    ? { frequency: "monthly", hour, minute, monthDay }
    : null;
}

/** Collapse a weekday list to the most compact cron day-of-week token. */
export function compressWeekdays(days: number[]): string {
  const sorted = [...new Set(days)].sort((left, right) => left - right);
  if (sorted.length >= 7) return "*";
  const contiguous = sorted.every((day, index) => index === 0 || day === sorted[index - 1] + 1);
  if (contiguous && sorted.length >= 3) return `${sorted[0]}-${sorted[sorted.length - 1]}`;
  return sorted.join(",");
}

/** Project the builder model to a five-field cron string. */
export function compileCron(model: CronModel): string | null {
  switch (model.frequency) {
    case "minutes":
      return `*/${model.everyMinutes} * * * *`;
    case "hourly":
      return `${model.hourlyMinute} * * * *`;
    case "daily":
      return `${model.minute} ${model.hour} * * *`;
    case "weekly":
      return `${model.minute} ${model.hour} * * ${compressWeekdays(model.weekdays)}`;
    case "monthly":
      return `${model.minute} ${model.hour} ${model.monthDay} * *`;
    case "custom":
      return null;
  }
}

const DURATION_UNIT_MS: Readonly<Record<string, number>> = {
  ns: 1e-6,
  us: 1e-3,
  "\u00b5s": 1e-3,
  "\u03bcs": 1e-3,
  ms: 1,
  s: 1_000,
  m: 60_000,
  h: 3_600_000,
};
const DURATION_SEGMENT = "(\\d+(?:\\.\\d*)?|\\.\\d+)(ns|us|\u00b5s|\u03bcs|ms|s|m|h)";
const DURATION_RE = new RegExp(`^\\+?(?:${DURATION_SEGMENT})+$`);
const DURATION_SEGMENT_RE = new RegExp(DURATION_SEGMENT, "g");
/** Go stores a duration as signed 64-bit nanoseconds. */
const MAX_DURATION_MS = 9_223_372_036_854;

/** Parse a positive Go duration (`30m`, `1.5h`, `2h30m`, `45s`) to milliseconds. */
export function parseDuration(value: string): number | null {
  const text = value.trim();
  if (!DURATION_RE.test(text)) return null;
  let milliseconds = 0;
  for (const [, amount, unit] of text.matchAll(DURATION_SEGMENT_RE)) {
    milliseconds += Number(amount) * DURATION_UNIT_MS[unit];
  }
  return milliseconds > 0 && milliseconds <= MAX_DURATION_MS ? milliseconds : null;
}

const SCHEDULE_TIME_RE = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2})(:\d{2}(?:\.\d+)?)?(Z|[+-]\d{2}:\d{2})?$/;

/**
 * Reads the time of a one-time schedule: an RFC 3339 instant from the daemon, or a
 * `datetime-local` value without an offset, which is UTC.
 */
export function localInputToDate(value: string): Date | null {
  const match = SCHEDULE_TIME_RE.exec(value.trim());
  if (!match) return null;
  const [, minutes, seconds = ":00", offset = "Z"] = match;
  const date = new Date(`${minutes}${seconds}${offset}`);
  return Number.isNaN(date.getTime()) ? null : date;
}

const RFC3339_CLOCK_RE = /T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/;

/**
 * The RFC 3339 text to send for a one-time schedule. A complete instant stays as it is,
 * because the daemon registers the job again when the text changes.
 */
export function scheduleTimeText(value: string): string {
  const text = value.trim();
  const date = localInputToDate(text);
  return date && RFC3339_CLOCK_RE.test(text) ? text : toRfc3339(date);
}

/** Render a `Date` as the timezone-naive `datetime-local` string in UTC. */
export function dateToLocalInput(date: Date): string {
  return (
    `${date.getUTCFullYear()}-${pad2(date.getUTCMonth() + 1)}-${pad2(date.getUTCDate())}` +
    `T${pad2(date.getUTCHours())}:${pad2(date.getUTCMinutes())}`
  );
}

export function toRfc3339(date: Date | null): string {
  return date ? date.toISOString().replace(/\.\d{3}Z$/, "Z") : "";
}

export function defaultAtLocal(now: number = Date.now()): string {
  const date = new Date(now + DAY_MS);
  date.setUTCMinutes(0, 0, 0);
  return dateToLocalInput(date);
}
