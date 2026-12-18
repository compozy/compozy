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

const WEEKDAY_LABELS: Record<CheckInWeekday, string> = {
  mon: "Mon",
  tue: "Tue",
  wed: "Wed",
  thu: "Thu",
  fri: "Fri",
  sat: "Sat",
  sun: "Sun",
};

const INTL_WEEKDAY: Record<string, CheckInWeekday> = {
  mon: "mon",
  tue: "tue",
  wed: "wed",
  thu: "thu",
  fri: "fri",
  sat: "sat",
  sun: "sun",
};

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

export function everyLabel(stop: number) {
  return `Every ${HOW_OFTEN[stop]!.label}`;
}

export function scheduleSummary(settings: CheckInSettings, on: boolean) {
  if (!on) return "Off";
  const [start, end] = settings.hours;
  const activeDays = settings.activeDays ?? CHECK_IN_WEEKDAYS;
  const customDays = activeDays.length > 0 && activeDays.length < 7;
  const hoursPart =
    start === ALL_DAY[0] && end === ALL_DAY[1]
      ? "all day"
      : `${formatClock(start)} to ${formatClock(end)}`;
  if (customDays) {
    return `${everyLabel(settings.stop)} · ${formatActiveDaysSummary(activeDays)}, ${hoursPart}`;
  }
  return `${everyLabel(settings.stop)}, ${hoursPart}`;
}

function resting(hour: number, settings: CheckInSettings) {
  return settings.lunch && hour >= LUNCH[0] && hour < LUNCH[1];
}

function upcoming(settings: CheckInSettings, now: number) {
  const step = HOW_OFTEN[settings.stop]!.minutes / 60;
  const [start, end] = settings.hours;
  const slots: number[] = [];
  for (let hour = start; hour < end; hour += step) {
    if (hour > now && !resting(hour, settings)) slots.push(hour);
  }
  return slots;
}

export interface NextCheckIn {
  day: string;
  time: string;
  /** Plain distance from now, for today only. */
  distance?: string;
}

function distance(minutes: number) {
  if (minutes < 60) return `in ${minutes} min`;
  const whole = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest === 0 ? `in ${whole} hr` : `in ${whole} hr ${rest} min`;
}

/** Weekday token on the file's wall clock. */
export function weekdayInZone(date: Date, timezone: string): CheckInWeekday {
  try {
    const short = new Intl.DateTimeFormat("en-US", {
      timeZone: timezone,
      weekday: "short",
    })
      .format(date)
      .slice(0, 3)
      .toLowerCase();
    return INTL_WEEKDAY[short] ?? CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
  } catch {
    return CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
  }
}

function nextActiveWeekdayOffset(
  activeDays: readonly CheckInWeekday[],
  today: CheckInWeekday,
  startOffset: number
): { offset: number; weekday: CheckInWeekday } {
  const allowed = new Set(activeDays.length > 0 ? activeDays : CHECK_IN_WEEKDAYS);
  const todayIndex = CHECK_IN_WEEKDAYS.indexOf(today);
  for (let offset = startOffset; offset <= 7; offset += 1) {
    const weekday = CHECK_IN_WEEKDAYS[(todayIndex + offset) % 7]!;
    if (allowed.has(weekday)) return { offset, weekday };
  }
  return { offset: 1, weekday: CHECK_IN_WEEKDAYS[(todayIndex + 1) % 7]! };
}

/** What the schedule on screen would do. `fresh`: just turned on, so one gap from now. */
export function previewNextCheckIn(
  settings: CheckInSettings,
  now: number,
  fresh = false,
  todayWeekday?: CheckInWeekday
): NextCheckIn {
  const activeDays = settings.activeDays ?? CHECK_IN_WEEKDAYS;
  const allDays = activeDays.length === 0 || activeDays.length === 7;
  const today = todayWeekday ?? CHECK_IN_WEEKDAYS[(new Date().getDay() + 6) % 7]!;
  const todayActive = allDays || activeDays.includes(today);

  if (todayActive) {
    const step = HOW_OFTEN[settings.stop]!.minutes / 60;
    const wanted = fresh ? now + step : undefined;
    const hour =
      wanted !== undefined && wanted < settings.hours[1] ? wanted : upcoming(settings, now)[0];
    if (hour !== undefined) {
      return {
        day: "Today",
        time: formatMinutes(hour),
        distance: distance(Math.round((hour - now) * 60)),
      };
    }
  }

  if (allDays) {
    return { day: "Tomorrow", time: formatMinutes(settings.hours[0]) };
  }

  const next = nextActiveWeekdayOffset(activeDays, today, 1);
  return {
    day: next.offset === 1 ? "Tomorrow" : WEEKDAY_LABELS[next.weekday],
    time: formatMinutes(settings.hours[0]),
  };
}

function dayKey(date: Date) {
  return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`;
}

/** The server's `next_wake_at`, read the way the preview reads. */
export function scheduledNextCheckIn(at: string, current: Date): NextCheckIn | null {
  const date = new Date(at);
  if (Number.isNaN(date.getTime())) return null;
  const hour = date.getHours() + date.getMinutes() / 60;
  const tomorrow = new Date(current);
  tomorrow.setDate(current.getDate() + 1);
  const today = dayKey(date) === dayKey(current);
  if (today) {
    return {
      day: "Today",
      time: formatMinutes(hour),
      distance: distance(Math.max(1, Math.round((date.getTime() - current.getTime()) / 60_000))),
    };
  }
  if (dayKey(date) === dayKey(tomorrow)) {
    return { day: "Tomorrow", time: formatMinutes(hour) };
  }
  const diffDays = (date.getTime() - current.getTime()) / 86_400_000;
  if (diffDays > 0 && diffDays <= 7) {
    const weekday = CHECK_IN_WEEKDAYS[(date.getDay() + 6) % 7]!;
    return { day: WEEKDAY_LABELS[weekday], time: formatMinutes(hour) };
  }
  return null;
}

/** Hours since midnight, on the file's wall clock. */
export function hourInZone(date: Date, timezone: string) {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone: timezone,
    hour: "numeric",
    minute: "numeric",
    hourCycle: "h23",
  }).formatToParts(date);
  const read = (type: string) => Number(parts.find(part => part.type === type)?.value ?? 0);
  return read("hour") + read("minute") / 60;
}

/** Today's strip: what happened, then what's still ahead on the schedule on screen. */
export function dayCells(
  settings: CheckInSettings,
  past: readonly PastCheckIn[],
  now: number,
  running: boolean
) {
  const ahead = running ? upcoming(settings, now) : [];
  const cells: DayCell[] = [
    ...past.map(item => item.cell),
    ...ahead.map((_, index): DayCell => (index === 0 ? "next" : "later")),
  ];
  return { cells, done: past.length, total: cells.length };
}
