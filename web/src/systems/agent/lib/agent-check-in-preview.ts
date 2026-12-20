import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { formatActiveDaysSummary } from "@compozy/ui";

import type { DayCell, PastCheckIn } from "./agent-check-in-activity";
import {
  CHECK_IN_WEEKDAYS,
  HOW_OFTEN,
  LUNCH,
  type CheckInSettings,
  type CheckInWeekday,
} from "./agent-check-in-form";

const ALL_DAY: readonly [number, number] = [0, 24];

const WEEKDAY_LABELS = (locale: Locale): Record<CheckInWeekday, string> => ({
  get mon() {
    return m.agent_editors_mon({}, { locale });
  },
  get tue() {
    return m.agent_editors_tue({}, { locale });
  },
  get wed() {
    return m.agent_editors_wed({}, { locale });
  },
  get thu() {
    return m.agent_editors_thu({}, { locale });
  },
  get fri() {
    return m.agent_editors_fri({}, { locale });
  },
  get sat() {
    return m.agent_editors_sat({}, { locale });
  },
  get sun() {
    return m.agent_editors_sun({}, { locale });
  },
});

// Keep the formatter tokens stable when the display language changes.
const INTL_WEEKDAY: Record<string, CheckInWeekday> = {
  mon: "mon",
  tue: "tue",
  wed: "wed",
  thu: "thu",
  fri: "fri",
  sat: "sat",
  sun: "sun",
};

const WEEKDAY_FORMATTERS = new Map<string, Intl.DateTimeFormat>();
const HOUR_FORMATTERS = new Map<string, Intl.DateTimeFormat>();

function getWeekdayFormatter(timezone: string): Intl.DateTimeFormat {
  let formatter = WEEKDAY_FORMATTERS.get(timezone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat("en-US", {
      timeZone: timezone,
      weekday: "short",
    });
    WEEKDAY_FORMATTERS.set(timezone, formatter);
  }
  return formatter;
}

function getHourFormatter(timezone: string): Intl.DateTimeFormat {
  let formatter = HOUR_FORMATTERS.get(timezone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat("en-US", {
      timeZone: timezone,
      hour: "numeric",
      minute: "numeric",
      hourCycle: "h23",
    });
    HOUR_FORMATTERS.set(timezone, formatter);
  }
  return formatter;
}

/** A half-hour step of the day as `09:30`. */
export function formatClock(hour: number) {
  const whole = Math.floor(hour);
  return `${String(whole).padStart(2, "0")}:${hour % 1 === 0 ? "00" : "30"}`;
}

function formatMinutes(hour: number) {
  const minutes = Math.round(hour * 60);
  const mm = String(minutes % 60).padStart(2, "0");
  return `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${mm}`;
}

export function everyLabel(stop: number, locale: Locale = getLocale()) {
  return m.agent_editors_every_label({ label: String(HOW_OFTEN[stop]!.label(locale)) }, { locale });
}

function matchesDays(days: readonly CheckInWeekday[] | undefined, day: CheckInWeekday): boolean {
  return !days || days.length === 0 || days.includes(day);
}

/** Effective shift-start weekdays honoring both top-level `activeDays` and per-window `activeWindowDays`. */
function effectiveActiveDays(settings: CheckInSettings): readonly CheckInWeekday[] {
  const topDays = settings.activeDays;
  const windowDays = settings.kept.activeWindowDays;
  if (!windowDays || windowDays.length === 0) {
    return topDays && topDays.length > 0 ? topDays : CHECK_IN_WEEKDAYS;
  }
  const base = topDays && topDays.length > 0 ? topDays : CHECK_IN_WEEKDAYS;
  const allowedWindow = new Set(windowDays);
  return base.filter(day => allowedWindow.has(day));
}

function previousWeekday(day: CheckInWeekday): CheckInWeekday {
  const index = CHECK_IN_WEEKDAYS.indexOf(day);
  return CHECK_IN_WEEKDAYS[(index + 6) % 7]!;
}

function addWeekdayOffset(day: CheckInWeekday, offset: number): CheckInWeekday {
  const index = CHECK_IN_WEEKDAYS.indexOf(day);
  return CHECK_IN_WEEKDAYS[(index + offset) % 7]!;
}

export function scheduleSummary(
  settings: CheckInSettings,
  on: boolean,
  locale: Locale = getLocale()
) {
  if (!on) return m.agent_editors_off({}, { locale });
  const [start, end] = settings.hours;
  const activeDays = effectiveActiveDays(settings);
  const customDays = activeDays.length > 0 && activeDays.length < 7;
  const hoursPart =
    start === ALL_DAY[0] && end === ALL_DAY[1]
      ? m.agent_editors_all_day({}, { locale })
      : m.agent_editors_format_clock_to_format_clock_1(
          {
            format_clock: String(formatClock(start)),
            format_clock_1: String(formatClock(end)),
          },
          { locale }
        );
  if (customDays) {
    return `${everyLabel(settings.stop, locale)} · ${formatActiveDaysSummary(activeDays)}, ${hoursPart}`;
  }
  return `${everyLabel(settings.stop, locale)}, ${hoursPart}`;
}

function resting(hour: number, settings: CheckInSettings, day: CheckInWeekday) {
  return (
    settings.lunch &&
    hour >= LUNCH[0] &&
    hour < LUNCH[1] &&
    matchesDays(settings.kept.quietWindowDays, day)
  );
}

function isAllowedAt(settings: CheckInSettings, day: CheckInWeekday, hour: number): boolean {
  if (hour < 0 || hour >= 24 || resting(hour, settings, day)) return false;
  const [start, end] = settings.hours;
  const overnight = start >= end;
  const shiftDay = overnight && hour < end ? previousWeekday(day) : day;
  if (!matchesDays(settings.activeDays, shiftDay)) return false;
  if (!matchesDays(settings.kept.activeWindowDays, shiftDay)) return false;
  if (overnight) {
    return hour >= start || hour < end;
  }
  return hour >= start && hour < end;
}

/** Allowed check-in slots on one local weekday, honoring per-window days and overnight carryover. */
function slotsForDay(settings: CheckInSettings, day: CheckInWeekday): number[] {
  const step = HOW_OFTEN[settings.stop]!.minutes / 60;
  const [start, end] = settings.hours;
  const overnight = start >= end;
  const slots: number[] = [];

  if (!overnight) {
    if (
      !matchesDays(settings.activeDays, day) ||
      !matchesDays(settings.kept.activeWindowDays, day)
    ) {
      return slots;
    }
    for (let hour = start; hour < end; hour += step) {
      if (!resting(hour, settings, day)) slots.push(hour);
    }
    return slots;
  }

  // Overnight carryover [0, end) belongs to the previous weekday's shift.
  const prev = previousWeekday(day);
  if (
    end > 0 &&
    matchesDays(settings.activeDays, prev) &&
    matchesDays(settings.kept.activeWindowDays, prev)
  ) {
    for (let offsetHour = start; offsetHour < 24 + end; offsetHour += step) {
      if (offsetHour < 24) continue;
      const hour = offsetHour - 24;
      if (!resting(hour, settings, day)) slots.push(hour);
    }
  }

  // Evening portion [start, 24) belongs to today's shift.
  if (matchesDays(settings.activeDays, day) && matchesDays(settings.kept.activeWindowDays, day)) {
    for (let hour = start; hour < 24; hour += step) {
      if (!resting(hour, settings, day)) slots.push(hour);
    }
  }

  return slots;
}

function upcoming(settings: CheckInSettings, now: number, day: CheckInWeekday) {
  return slotsForDay(settings, day).filter(hour => hour > now);
}

export interface NextCheckIn {
  day: string;
  time: string;
  /** Plain distance from now, for today only. */
  distance?: string;
}

function distance(minutes: number, locale: Locale = getLocale()) {
  if (minutes < 60) return m.agent_editors_in_minutes_min({ minutes }, { locale });
  const whole = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest === 0
    ? m.agent_editors_in_whole_hr({ whole }, { locale })
    : m.agent_editors_in_whole_hr_rest_min({ whole, rest }, { locale });
}

/** Weekday token on the file's wall clock. */
export function weekdayInZone(date: Date, timezone: string): CheckInWeekday {
  try {
    const short = getWeekdayFormatter(timezone).format(date).slice(0, 3).toLowerCase();
    return INTL_WEEKDAY[short] ?? CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
  } catch {
    return CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
  }
}

/** What the schedule on screen would do. `fresh`: just turned on, so one gap from now. */
export function previewNextCheckIn(
  settings: CheckInSettings,
  now: number,
  fresh = false,
  todayWeekday?: CheckInWeekday,
  locale: Locale = getLocale()
): NextCheckIn {
  const today = todayWeekday ?? CHECK_IN_WEEKDAYS[(new Date().getDay() + 6) % 7]!;
  const step = HOW_OFTEN[settings.stop]!.minutes / 60;

  if (fresh) {
    const wanted = now + step;
    if (wanted < 24 && isAllowedAt(settings, today, wanted)) {
      return {
        day: m.agent_editors_today_9({}, { locale }),
        time: formatMinutes(wanted),
        distance: distance(Math.round((wanted - now) * 60), locale),
      };
    }
  }

  const nextToday = upcoming(settings, now, today)[0];
  if (nextToday !== undefined) {
    return {
      day: m.agent_editors_today_9({}, { locale }),
      time: formatMinutes(nextToday),
      distance: distance(Math.round((nextToday - now) * 60), locale),
    };
  }

  for (let offset = 1; offset <= 7; offset += 1) {
    const candidateDay = addWeekdayOffset(today, offset);
    const firstSlot = slotsForDay(settings, candidateDay)[0];
    if (firstSlot !== undefined) {
      return {
        day:
          offset === 1
            ? m.agent_editors_tomorrow({}, { locale })
            : WEEKDAY_LABELS(locale)[candidateDay],
        time: formatMinutes(firstSlot),
      };
    }
  }

  return { day: m.agent_editors_tomorrow({}, { locale }), time: formatMinutes(settings.hours[0]) };
}

function dayKey(date: Date) {
  return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`;
}

/** The server's `next_wake_at`, read the way the preview reads. */
export function scheduledNextCheckIn(
  at: string,
  current: Date,
  locale: Locale = getLocale()
): NextCheckIn | null {
  const date = new Date(at);
  if (Number.isNaN(date.getTime())) return null;
  const hour = date.getHours() + date.getMinutes() / 60;
  const tomorrow = new Date(current);
  tomorrow.setDate(current.getDate() + 1);
  const today = dayKey(date) === dayKey(current);
  if (today) {
    return {
      day: m.agent_editors_today_9({}, { locale }),
      time: formatMinutes(hour),
      distance: distance(
        Math.max(1, Math.round((date.getTime() - current.getTime()) / 60_000)),
        locale
      ),
    };
  }
  if (dayKey(date) === dayKey(tomorrow)) {
    return { day: m.agent_editors_tomorrow({}, { locale }), time: formatMinutes(hour) };
  }
  const diffDays = (date.getTime() - current.getTime()) / 86_400_000;
  if (diffDays > 0 && diffDays <= 7) {
    const weekday = CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
    return { day: WEEKDAY_LABELS(locale)[weekday], time: formatMinutes(hour) };
  }
  return null;
}

/** Hours since midnight, on the file's wall clock. */
export function hourInZone(date: Date, timezone: string) {
  const parts = getHourFormatter(timezone).formatToParts(date);
  const read = (type: string) => Number(parts.find(part => part.type === type)?.value ?? 0);
  return read("hour") + read("minute") / 60;
}

/** Today's strip: what happened, then what's still ahead on the schedule on screen. */
export function dayCells(
  settings: CheckInSettings,
  past: readonly PastCheckIn[],
  now: number,
  running: boolean,
  todayWeekday?: CheckInWeekday
) {
  const today = todayWeekday ?? CHECK_IN_WEEKDAYS[(new Date().getDay() + 6) % 7]!;
  const ahead = running ? upcoming(settings, now, today) : [];
  const cells: DayCell[] = [
    ...past.map(item => item.cell),
    ...ahead.map((_, index): DayCell => (index === 0 ? "next" : "later")),
  ];
  return { cells, done: past.length, total: cells.length };
}
