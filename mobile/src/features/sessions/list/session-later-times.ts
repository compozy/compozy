import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import { yearUnlessNow } from "@/lib/time";

/** The limit of the computer for a Later reason, in Markdown characters. */
const REASON_LIMIT = 1000;
const HALF_HOUR_MS = 30 * 60_000;

export type LaterPreset = "three-hours" | "tomorrow" | "monday" | "two-weeks";

export const LATER_PRESETS: readonly LaterPreset[] = [
  "three-hours",
  "tomorrow",
  "monday",
  "two-weeks",
];

export function laterPresetLabel(preset: LaterPreset, locale: Locale): string {
  switch (preset) {
    case "three-hours":
      return m.mobile_list_in_3_hours({}, { locale });
    case "tomorrow":
      return m.mobile_list_tomorrow({}, { locale });
    case "monday":
      return m.mobile_list_next_monday({}, { locale });
    case "two-weeks":
      return m.mobile_list_in_2_weeks({}, { locale });
  }
}

function atNine(now: Date, daysAhead: number): Date {
  const date = new Date(now);
  date.setDate(date.getDate() + daysAhead);
  date.setHours(9, 0, 0, 0);
  return date;
}

/** Three hours ahead, moved to the next half hour. The move is elapsed time, not a clock field. */
function inThreeHours(now: Date): Date {
  const base = new Date(now.getTime() + 6 * HALF_HOUR_MS);
  const past =
    (base.getMinutes() % 30) * 60_000 + base.getSeconds() * 1000 + base.getMilliseconds();
  return new Date(base.getTime() + (past === 0 ? 0 : HALF_HOUR_MS - past));
}

/** The return times that the desktop offers. */
export function laterPresetTime(preset: LaterPreset, now: Date): Date {
  switch (preset) {
    case "three-hours":
      return inThreeHours(now);
    case "tomorrow":
      return atNine(now, 1);
    case "monday":
      return atNine(now, (8 - now.getDay()) % 7 || 7);
    case "two-weeks":
      return atNine(now, 14);
  }
}

/** "Mon, Dec 21, 9:00 AM", or "seg., 21 de dez., 9:00". Another year shows after the day. */
export function formatReturnTime(date: Date, now: Date, locale: Locale): string {
  return date.toLocaleString(locale, {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: yearUnlessNow(date, now),
    hour: "numeric",
    minute: "2-digit",
  });
}

export function laterReasonError(reason: string, locale: Locale): string | null {
  return Array.from(reason.trim()).length > REASON_LIMIT
    ? m.mobile_list_use_fewer_characters({ count: REASON_LIMIT }, { locale })
    : null;
}
