/**
 * Next-run calculation for 5-field cron expressions in an IANA time zone.
 *
 * The daemon skips missing local times. A fixed hour runs only on the first occurrence
 * of a repeated local time. A wildcard hour runs on both occurrences.
 */

import { parseCronFields, type ParsedCronFields } from "./schedule-cron";

const SECOND_MS = 1_000;
const MINUTE_MS = 60 * SECOND_MS;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;
/** The daemon stops its search after this number of years. */
const SEARCH_YEARS = 5;

const safeTimezoneCache = new Map<string, string>();
const partsFormatterCache = new Map<string, Intl.DateTimeFormat>();

function getPartsFormatter(timeZone: string): Intl.DateTimeFormat {
  let formatter = partsFormatterCache.get(timeZone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat("en-US", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    });
    partsFormatterCache.set(timeZone, formatter);
  }
  return formatter;
}

/** Returns `timeZone` when the runtime knows it, or `"UTC"`. */
export function resolveSafeTimezone(timeZone: string): string {
  const trimmed = timeZone.trim();
  if (!trimmed) return "UTC";
  const cached = safeTimezoneCache.get(trimmed);
  if (cached) return cached;
  let resolved = trimmed;
  try {
    getPartsFormatter(trimmed);
  } catch {
    resolved = "UTC";
  }
  safeTimezoneCache.set(trimmed, resolved);
  return resolved;
}

function zoneOffsetMs(instantMs: number, timeZone: string): number {
  if (timeZone === "UTC") return 0;
  let year = 1970;
  let month = 1;
  let day = 1;
  let hour = 0;
  let minute = 0;
  for (const part of getPartsFormatter(timeZone).formatToParts(instantMs)) {
    if (part.type === "year") year = Number(part.value);
    else if (part.type === "month") month = Number(part.value);
    else if (part.type === "day") day = Number(part.value);
    else if (part.type === "hour") hour = Number(part.value) % 24;
    else if (part.type === "minute") minute = Number(part.value);
  }
  const wallMs = Date.UTC(year, month - 1, day, hour, minute);
  return wallMs - Math.floor(instantMs / MINUTE_MS) * MINUTE_MS;
}

/** A position of the search. The UTC fields of `wall` are the local clock at `instant`. */
interface CronCursor {
  readonly timeZone: string;
  instant: number;
  wall: Date;
  /** The search left its start, so the smaller fields already have their first value. */
  aligned: boolean;
}

function moveTo(cursor: CronCursor, instant: number): void {
  cursor.instant = instant;
  cursor.wall = new Date(instant + zoneOffsetMs(instant, cursor.timeZone));
}

/** Moves to a local time. Go resolves a local time that does not exist in the same way. */
function moveToWall(cursor: CronCursor, wallMs: number): void {
  const guess = wallMs - zoneOffsetMs(wallMs, cursor.timeZone);
  moveTo(cursor, wallMs - zoneOffsetMs(guess, cursor.timeZone));
}

function matchesDay(fields: ParsedCronFields, wall: Date): boolean {
  const dayOfMonth = fields.daysOfMonth.has(wall.getUTCDate());
  const dayOfWeek = fields.daysOfWeek.has(wall.getUTCDay());
  return fields.domWildcard || fields.dowWildcard
    ? dayOfMonth && dayOfWeek
    : dayOfMonth || dayOfWeek;
}

// Each seek function moves the cursor to the first match of one field. It returns false when
// a larger field changed, because the search must then check the larger fields again.

function seekMonth(cursor: CronCursor, fields: ParsedCronFields): boolean {
  while (!fields.months.has(cursor.wall.getUTCMonth() + 1)) {
    if (!cursor.aligned) {
      cursor.aligned = true;
      moveToWall(cursor, Date.UTC(cursor.wall.getUTCFullYear(), cursor.wall.getUTCMonth(), 1));
    }
    const next = new Date(cursor.wall);
    next.setUTCMonth(next.getUTCMonth() + 1);
    moveToWall(cursor, next.getTime());
    if (cursor.wall.getUTCMonth() === 0) return false;
  }
  return true;
}

function seekDay(cursor: CronCursor, fields: ParsedCronFields): boolean {
  while (!matchesDay(fields, cursor.wall)) {
    if (!cursor.aligned) {
      cursor.aligned = true;
      moveToWall(cursor, Math.floor(cursor.wall.getTime() / DAY_MS) * DAY_MS);
    }
    moveToWall(cursor, cursor.wall.getTime() + DAY_MS);
    // Midnight does not exist on some days of a time change, and the clock is then not at 0.
    const hour = cursor.wall.getUTCHours();
    if (hour !== 0) {
      moveTo(cursor, cursor.instant + (hour > 12 ? 24 - hour : -hour) * HOUR_MS);
    }
    if (cursor.wall.getUTCDate() === 1) return false;
  }
  return true;
}

function seekHour(cursor: CronCursor, hours: ReadonlySet<number>): boolean {
  while (!hours.has(cursor.wall.getUTCHours())) {
    if (!cursor.aligned) {
      cursor.aligned = true;
      moveToWall(cursor, Math.floor(cursor.wall.getTime() / HOUR_MS) * HOUR_MS);
    }
    moveTo(cursor, cursor.instant + HOUR_MS);
    if (cursor.wall.getUTCHours() === 0) return false;
  }
  return true;
}

function seekMinute(cursor: CronCursor, minutes: ReadonlySet<number>): boolean {
  while (!minutes.has(cursor.wall.getUTCMinutes())) {
    if (!cursor.aligned) {
      cursor.aligned = true;
      moveTo(cursor, Math.floor(cursor.instant / MINUTE_MS) * MINUTE_MS);
    }
    moveTo(cursor, cursor.instant + MINUTE_MS);
    if (cursor.wall.getUTCMinutes() === 0) return false;
  }
  return true;
}

/** A run starts at second 0 of its minute. */
function seekMinuteStart(cursor: CronCursor): boolean {
  if (cursor.wall.getUTCSeconds() === 0) return true;
  cursor.aligned = true;
  moveTo(cursor, Math.floor(cursor.instant / MINUTE_MS) * MINUTE_MS + MINUTE_MS);
  return false;
}

function nextCronRun(fields: ParsedCronFields, afterMs: number, timeZone: string): number | null {
  if (!Number.isFinite(afterMs)) return null;
  const start = Math.floor(afterMs / SECOND_MS) * SECOND_MS + SECOND_MS;
  const cursor: CronCursor = { timeZone, instant: start, wall: new Date(start), aligned: false };
  moveTo(cursor, start);
  const hours = new Set(fields.hours);
  const minutes = new Set(fields.minutes);
  const lastYear = cursor.wall.getUTCFullYear() + SEARCH_YEARS;
  while (cursor.wall.getUTCFullYear() <= lastYear) {
    if (
      seekMonth(cursor, fields) &&
      seekDay(cursor, fields) &&
      seekHour(cursor, hours) &&
      seekMinute(cursor, minutes) &&
      seekMinuteStart(cursor)
    ) {
      return cursor.instant;
    }
  }
  return null;
}

/** Compare both offsets at the same wall time. Changes can be shorter than one hour. */
function repeatsWallTime(instant: number, timeZone: string): boolean {
  const offset = zoneOffsetMs(instant, timeZone);
  const previous = zoneOffsetMs(instant - DAY_MS, timeZone);
  if (previous <= offset) return false;
  return zoneOffsetMs(instant - (previous - offset), timeZone) === previous;
}

/**
 * Returns the next `count` runs of a cron expression after `now` in `timeZone`. The list is
 * shorter when the daemon finds no more runs, and empty when the expression is not valid.
 */
export function computeNextCronRuns(
  expr: string,
  options: { count: number; now: Date; timeZone: string }
): Date[] {
  const fields = parseCronFields(expr);
  if (!fields) return [];
  const timeZone = resolveSafeTimezone(options.timeZone);
  const hour = expr.trim().split(/\s+/)[1] ?? "";
  const fixedHour = !hour.startsWith("*") && hour !== "?";
  const runs: Date[] = [];
  let after = options.now.getTime();
  while (runs.length < options.count) {
    const next = nextCronRun(fields, after, timeZone);
    if (next === null) break;
    after = next;
    if (fixedHour && repeatsWallTime(next, timeZone)) continue;
    runs.push(new Date(next));
  }
  return runs;
}
