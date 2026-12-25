import * as m from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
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

export function weekdayItems(locale = getLocale()): readonly WeekdayItem[] {
  return [
    { key: "mon", short: m.ui_mon({}, { locale }), full: m.ui_monday({}, { locale }), jsDay: 1 },
    { key: "tue", short: m.ui_tue({}, { locale }), full: m.ui_tuesday({}, { locale }), jsDay: 2 },
    { key: "wed", short: m.ui_wed({}, { locale }), full: m.ui_wednesday({}, { locale }), jsDay: 3 },
    { key: "thu", short: m.ui_thu({}, { locale }), full: m.ui_thursday({}, { locale }), jsDay: 4 },
    { key: "fri", short: m.ui_fri({}, { locale }), full: m.ui_friday({}, { locale }), jsDay: 5 },
    { key: "sat", short: m.ui_sat({}, { locale }), full: m.ui_saturday({}, { locale }), jsDay: 6 },
    { key: "sun", short: m.ui_sun({}, { locale }), full: m.ui_sunday({}, { locale }), jsDay: 0 },
  ];
}

export const WEEKDAY_ITEMS = weekdayItems("en");

export const ALL_WEEKDAYS: readonly Weekday[] = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
export const WORK_WEEKDAYS: readonly Weekday[] = ["mon", "tue", "wed", "thu", "fri"];
export const WEEKEND_DAYS: readonly Weekday[] = ["sat", "sun"];

export function activeDaysPresets(locale = getLocale()): readonly ActiveDaysPreset[] {
  return [
    { label: m.ui_every_day({}, { locale }), days: ALL_WEEKDAYS },
    { label: m.ui_weekdays({}, { locale }), days: WORK_WEEKDAYS },
    { label: m.ui_weekends({}, { locale }), days: WEEKEND_DAYS },
  ];
}

export const DEFAULT_ACTIVE_DAYS_PRESETS = activeDaysPresets("en");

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
export function formatActiveDaysSummary(days: readonly Weekday[], locale = getLocale()): string {
  const selected = new Set<Weekday>(days);
  const ordered: WeekdayItem[] = [];
  for (const item of weekdayItems(locale)) {
    if (selected.has(item.key)) ordered.push(item);
  }
  if (ordered.length === 7) return m.ui_every_day({}, { locale });
  if (ordered.length === 5 && ordered.every(item => WORK_WEEKDAY_SET.has(item.key))) {
    return m.ui_weekdays({}, { locale });
  }
  if (ordered.length === 2 && ordered.every(item => WEEKEND_DAY_SET.has(item.key))) {
    return m.ui_weekends({}, { locale });
  }
  if (ordered.length === 0) return m.ui_no_days({}, { locale });
  if (ordered.length === 1) return ordered[0]!.full;
  if (ordered.length === 2)
    return m.ui_two_days({ first: ordered[0]!.short, second: ordered[1]!.short }, { locale });
  return ordered.map(item => item.short).join(", ");
}
