import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { pad2, parseCron } from "./cron-engine-parsing";

const dowLongForLocale = (locale = getLocale()) =>
  [
    m.automation_sunday({}, { locale }),
    m.automation_monday({}, { locale }),
    m.automation_tuesday({}, { locale }),
    m.automation_wednesday({}, { locale }),
    m.automation_thursday({}, { locale }),
    m.automation_friday({}, { locale }),
    m.automation_saturday({}, { locale }),
  ] as const;
const dowShortForLocale = (locale = getLocale()) =>
  [
    m.automation_sun({}, { locale }),
    m.automation_mon({}, { locale }),
    m.automation_tue({}, { locale }),
    m.automation_wed({}, { locale }),
    m.automation_thu({}, { locale }),
    m.automation_fri({}, { locale }),
    m.automation_sat({}, { locale }),
  ] as const;
const monthShortForLocale = (locale = getLocale()) =>
  [
    m.automation_jan({}, { locale }),
    m.automation_feb({}, { locale }),
    m.automation_mar({}, { locale }),
    m.automation_apr({}, { locale }),
    m.automation_may({}, { locale }),
    m.automation_jun({}, { locale }),
    m.automation_jul({}, { locale }),
    m.automation_aug({}, { locale }),
    m.automation_sep({}, { locale }),
    m.automation_oct({}, { locale }),
    m.automation_nov({}, { locale }),
    m.automation_dec({}, { locale }),
  ] as const;

export function formatClock(hour: number, minute: number): string {
  return `${pad2(hour)}:${pad2(minute)}`;
}

function weekdayPhrase(set: Set<number>, locale = getLocale()): string {
  const days = [...set].sort((left, right) => left - right);
  if (days.length === 5 && days.join(",") === "1,2,3,4,5")
    return m.automation_every_weekday({}, { locale });
  if (days.length === 2 && days.join(",") === "0,6") return m.automation_weekends({}, { locale });
  if (days.length === 1)
    return m.automation_every_value({ value: dowLongForLocale(locale)[days[0]] }, { locale });
  return m.automation_on_value(
    { value: days.map(day => dowShortForLocale(locale)[day]).join(", ") },
    { locale }
  );
}

/** Plain-language rendering of a cron expression, or `null` for custom shapes. */
export function humanCron(expr: string, locale = getLocale()): string | null {
  const parts = String(expr).trim().split(/\s+/);
  const parsed = parseCron(expr, locale);
  if (!parsed) return null;

  const [minuteField, hourField, domField, monthField, dowField] = parts;
  const token = (field: string): number | null =>
    !field.includes(",") && !field.includes("-") && !field.includes("/") && field !== "*"
      ? Number.parseInt(field, 10)
      : null;
  const minute = token(minuteField);
  const hour = token(hourField);
  const everyMatch = minuteField.match(/^\*\/(\d+)$/);

  if (
    everyMatch &&
    hourField === "*" &&
    domField === "*" &&
    monthField === "*" &&
    dowField === "*"
  ) {
    return m.automation_every_value_minutes({ value: everyMatch[1] }, { locale });
  }
  if ([minuteField, hourField, domField, monthField, dowField].every(field => field === "*")) {
    return m.automation_every_minute({}, { locale });
  }
  if (
    minute !== null &&
    hourField === "*" &&
    domField === "*" &&
    monthField === "*" &&
    dowField === "*"
  ) {
    return minute === 0
      ? m.automation_every_hour_on_the_hour({}, { locale })
      : m.automation_every_hour_at_value({ value: pad2(minute) }, { locale });
  }
  if (minute !== null && hour !== null && domField === "*" && monthField === "*") {
    const isMidnight = hour === 0 && minute === 0;
    const time = isMidnight
      ? m.automation_midnight({}, { locale })
      : m.automation_at_value({ value: formatClock(hour, minute) }, { locale });
    if (dowField === "*")
      return isMidnight
        ? m.automation_every_day_at_midnight({}, { locale })
        : m.automation_every_day_time({ time }, { locale });
    return `${weekdayPhrase(parsed.dayOfWeek.set, locale)} ${isMidnight ? m.automation_at_midnight({}, { locale }) : time}`;
  }
  if (
    minute !== null &&
    hour !== null &&
    monthField === "*" &&
    dowField === "*" &&
    domField !== "*"
  ) {
    const day = token(domField);
    if (day !== null)
      return m.automation_on_day_day_of_every_month_at_value(
        { day, value: formatClock(hour, minute) },
        { locale }
      );
  }
  return null;
}

export function formatAbsoluteUtc(date: Date, locale = getLocale()): string {
  return (
    m.automation_value_value2_value3(
      {
        value: dowShortForLocale(locale)[date.getUTCDay()],
        value2: monthShortForLocale(locale)[date.getUTCMonth()],
        value3: date.getUTCDate(),
      },
      { locale }
    ) + formatClock(date.getUTCHours(), date.getUTCMinutes())
  );
}

export function formatRelative(date: Date, now: number = Date.now(), locale = getLocale()): string {
  const seconds = Math.round((date.getTime() - now) / 1_000);
  if (seconds < 0) return m.automation_now({}, { locale });
  if (seconds < 60) return m.automation_in_seconds_s({ seconds }, { locale });
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return m.automation_in_minutes_min({ minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  const remainingMinutes = minutes % 60;
  if (hours < 24)
    return m.automation_in_hours_h_value(
      {
        hours,
        value: remainingMinutes
          ? m.automation_remainingminutes_m({ remainingMinutes }, { locale })
          : "",
      },
      { locale }
    );
  const days = Math.floor(hours / 24);
  const remainingHours = hours % 24;
  return m.automation_in_days_d_value(
    {
      days,
      value: remainingHours ? m.automation_remaininghours_h({ remainingHours }, { locale }) : "",
    },
    { locale }
  );
}

export function scheduleConstants(locale = getLocale()) {
  return {
    DOW_LONG: dowLongForLocale(locale),
    DOW_SHORT: dowShortForLocale(locale),
    MONTH_SHORT: monthShortForLocale(locale),
  } as const;
}

export const SCHEDULE_CONSTANTS = {
  get DOW_LONG() {
    return scheduleConstants().DOW_LONG;
  },
  get DOW_SHORT() {
    return scheduleConstants().DOW_SHORT;
  },
  get MONTH_SHORT() {
    return scheduleConstants().MONTH_SHORT;
  },
} as const;
