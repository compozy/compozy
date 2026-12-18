/**
 * Canonical weekday tokens, presets, normalization, and plain-language summary
 * formatting shared by `ActiveDaysPicker` and `SchedulePicker`.
 */

export type Weekday = "mon" | "tue" | "wed" | "thu" | "fri" | "sat" | "sun";

export interface WeekdayItem {
  readonly key: Weekday;
  readonly short: string;
  readonly full: string;
  /** Standard JS `Date.prototype.getDay()` / cron weekday index (`0` = Sun .. `6` = Sat). */
  readonly jsDay: number;
}

export interface ActiveDaysPreset {
  readonly label: string;
  readonly days: readonly Weekday[];
}

export const WEEKDAY_ITEMS: readonly WeekdayItem[] = [
  { key: "mon", short: "Mon", full: "Monday", jsDay: 1 },
  { key: "tue", short: "Tue", full: "Tuesday", jsDay: 2 },
  { key: "wed", short: "Wed", full: "Wednesday", jsDay: 3 },
  { key: "thu", short: "Thu", full: "Thursday", jsDay: 4 },
  { key: "fri", short: "Fri", full: "Friday", jsDay: 5 },
  { key: "sat", short: "Sat", full: "Saturday", jsDay: 6 },
  { key: "sun", short: "Sun", full: "Sunday", jsDay: 0 },
];

export const ALL_WEEKDAYS: readonly Weekday[] = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
export const WORK_WEEKDAYS: readonly Weekday[] = ["mon", "tue", "wed", "thu", "fri"];
export const WEEKEND_DAYS: readonly Weekday[] = ["sat", "sun"];

export const DEFAULT_ACTIVE_DAYS_PRESETS: readonly ActiveDaysPreset[] = [
  { label: "Every day", days: ALL_WEEKDAYS },
  { label: "Weekdays", days: WORK_WEEKDAYS },
  { label: "Weekends", days: WEEKEND_DAYS },
];

const WORK_WEEKDAY_SET = new Set<Weekday>(WORK_WEEKDAYS);
const WEEKEND_DAY_SET = new Set<Weekday>(WEEKEND_DAYS);

/** Deduplicates and orders weekday tokens in canonical `mon..sun` order. */
export function normalizeWeekdays(days: readonly Weekday[]): Weekday[] {
  const selected = new Set<Weekday>(days);
  const ordered: Weekday[] = [];
  for (const item of WEEKDAY_ITEMS) {
    if (selected.has(item.key)) ordered.push(item.key);
  }
  return ordered;
}

/** Order- and duplicate-insensitive equality between two weekday collections. */
export function sameWeekdays(a: readonly Weekday[], b: readonly Weekday[]): boolean {
  const setA = new Set<Weekday>(a);
  const setB = new Set<Weekday>(b);
  if (setA.size !== setB.size) return false;
  for (const day of setA) {
    if (!setB.has(day)) return false;
  }
  return true;
}

/**
 * Formats selected weekdays into a concise plain-language summary:
 * `"Every day"`, `"Weekdays"`, `"Weekends"`, `"Monday"`, `"Tue & Wed"`, `"Mon, Wed, Fri"`.
 */
export function formatActiveDaysSummary(days: readonly Weekday[]): string {
  const selected = new Set<Weekday>(days);
  const ordered: WeekdayItem[] = [];
  for (const item of WEEKDAY_ITEMS) {
    if (selected.has(item.key)) ordered.push(item);
  }
  if (ordered.length === 7) return "Every day";
  if (ordered.length === 5 && ordered.every(item => WORK_WEEKDAY_SET.has(item.key))) {
    return "Weekdays";
  }
  if (ordered.length === 2 && ordered.every(item => WEEKEND_DAY_SET.has(item.key))) {
    return "Weekends";
  }
  if (ordered.length === 0) return "No days";
  if (ordered.length === 1) return ordered[0]!.full;
  if (ordered.length === 2) return `${ordered[0]!.short} & ${ordered[1]!.short}`;
  return ordered.map(item => item.short).join(", ");
}
