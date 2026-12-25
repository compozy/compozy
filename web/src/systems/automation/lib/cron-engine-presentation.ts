import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { decodeCron, pad2 } from "./cron-engine-parsing";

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
export function formatClock(hour: number, minute: number): string {
  return `${pad2(hour)}:${pad2(minute)}`;
}

function clockPhrase({ hour, minute }: { hour: number; minute: number }, locale = getLocale()) {
  return m.automation_at_value({ value: formatClock(hour, minute) }, { locale });
}

function weekdayPhrase(days: readonly number[], locale = getLocale()): string {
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
  const model = decodeCron(expr);
  switch (model?.frequency) {
    case "minutes":
      return model.everyMinutes === 1
        ? m.automation_every_minute({}, { locale })
        : m.automation_every_value_minutes({ value: String(model.everyMinutes) }, { locale });
    case "hourly":
      return model.hourlyMinute === 0
        ? m.automation_every_hour_on_the_hour({}, { locale })
        : m.automation_every_hour_at_value({ value: pad2(model.hourlyMinute) }, { locale });
    case "daily":
      return model.hour === 0 && model.minute === 0
        ? m.automation_every_day_at_midnight({}, { locale })
        : m.automation_every_day_time({ time: clockPhrase(model, locale) }, { locale });
    case "weekly":
      return `${weekdayPhrase(model.weekdays, locale)} ${
        model.hour === 0 && model.minute === 0
          ? m.automation_at_midnight({}, { locale })
          : clockPhrase(model, locale)
      }`;
    case "monthly":
      return m.automation_on_day_day_of_every_month_at_value(
        { day: model.monthDay, value: formatClock(model.hour, model.minute) },
        { locale }
      );
    default:
      return null;
  }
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
  } as const;
}

export const SCHEDULE_CONSTANTS = {
  get DOW_LONG() {
    return scheduleConstants().DOW_LONG;
  },
  get DOW_SHORT() {
    return scheduleConstants().DOW_SHORT;
  },
} as const;
