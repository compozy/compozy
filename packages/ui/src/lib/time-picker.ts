/**
 * Pure time parsing, formatting, and option generation for `TimePicker`.
 * Operates strictly on 24-hour `"HH:MM"` strings so consumers never depend on
 * browser-inconsistent `<input type="time">` widgets.
 */

/** Zero-padded 24-hour labels (`"00"`..`"23"`). */
export const TIME_PICKER_HOURS: readonly string[] = Array.from({ length: 24 }, (_, hour) =>
  String(hour).padStart(2, "0")
);

export interface ParsedTimeValue {
  hour: string;
  minute: string;
  hourNumber: number;
  minuteNumber: number;
  valid: boolean;
}

const TIME_VALUE_RE = /^(\d{1,2}):(\d{2})$/;

function clampStep(minuteStep: number): number {
  if (!Number.isFinite(minuteStep)) return 5;
  return Math.max(1, Math.min(60, Math.floor(minuteStep)));
}

/** Formats numeric hour (0–23) and minute (0–59) into zero-padded `"HH:MM"`. */
export function formatTimeValue(hour: number, minute: number): string {
  const safeHour = Math.max(0, Math.min(23, Math.floor(Number.isFinite(hour) ? hour : 0)));
  const safeMinute = Math.max(0, Math.min(59, Math.floor(Number.isFinite(minute) ? minute : 0)));
  return `${String(safeHour).padStart(2, "0")}:${String(safeMinute).padStart(2, "0")}`;
}

/**
 * Parses a `"HH:MM"` (or `"H:MM"`) 24-hour clock string.
 * Returns `{ valid: false, hour: "08", minute: "00", ... }` when malformed.
 */
export function parseTimeValue(value: string): ParsedTimeValue {
  const match = TIME_VALUE_RE.exec(value.trim());
  if (!match) {
    return { hour: "08", minute: "00", hourNumber: 8, minuteNumber: 0, valid: false };
  }
  const hourNumber = Number(match[1]);
  const minuteNumber = Number(match[2]);
  if (
    !Number.isInteger(hourNumber) ||
    !Number.isInteger(minuteNumber) ||
    hourNumber < 0 ||
    hourNumber > 23 ||
    minuteNumber < 0 ||
    minuteNumber > 59
  ) {
    return { hour: "08", minute: "00", hourNumber: 8, minuteNumber: 0, valid: false };
  }
  return {
    hour: String(hourNumber).padStart(2, "0"),
    minute: String(minuteNumber).padStart(2, "0"),
    hourNumber,
    minuteNumber,
    valid: true,
  };
}

/**
 * Generates zero-padded minute options for the given `minuteStep` (`"00"`..`"55"` for step 5).
 * When `includeMinute` is a valid off-step minute (e.g. `"17"`), it is inserted in sorted order
 * so controlled values always have a visible pressed option.
 */
export function timePickerMinutes(minuteStep = 5, includeMinute?: string): string[] {
  const step = clampStep(minuteStep);
  const values: number[] = [];
  for (let minute = 0; minute < 60; minute += step) {
    values.push(minute);
  }
  if (includeMinute && /^\d{2}$/.test(includeMinute)) {
    const parsed = Number(includeMinute);
    if (parsed >= 0 && parsed <= 59 && !values.includes(parsed)) {
      values.push(parsed);
      values.sort((a, b) => a - b);
    }
  }
  return values.map(minute => String(minute).padStart(2, "0"));
}

/**
 * Resolves `now` (defaulting to current local time) rounded to the nearest `minuteStep`
 * as a 24-hour `"HH:MM"` string.
 */
export function resolveNowTime(minuteStep = 5, now: Date = new Date()): string {
  const step = clampStep(minuteStep);
  const totalMinutes = now.getHours() * 60 + now.getMinutes();
  const rounded = Math.round(totalMinutes / step) * step;
  const wrapped = ((rounded % 1440) + 1440) % 1440;
  return formatTimeValue(Math.floor(wrapped / 60), wrapped % 60);
}
