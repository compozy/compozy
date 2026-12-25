import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";

function oneDecimal(value: number, locale: Locale): string {
  return value.toLocaleString(locale, { maximumFractionDigits: 1, useGrouping: false });
}

/** A count of events as a phrase: `1 event`, `23 events`. */
export function formatHomeEvents(count: number, locale: Locale): string {
  return count === 1
    ? m.dashboard_one_events({}, { locale })
    : m.dashboard_many_events({ count }, { locale });
}

/**
 * Compact token counts for KPI and chart figures: 1.2B, 1.4M, 2M, 320K, 950. Each unit starts where
 * the unit below it would round to 1000, so a figure never reads `1000K` or `1000M`.
 */
export function formatHomeTokens(total: number, locale: Locale): string {
  if (total >= 999_950_000) {
    return m.dashboard_value_b({ value: oneDecimal(total / 1_000_000_000, locale) }, { locale });
  }
  if (total >= 999_500) {
    return m.dashboard_value_m({ value: oneDecimal(total / 1_000_000, locale) }, { locale });
  }
  if (total >= 1_000) {
    return m.dashboard_value_k({ value: String(Math.round(total / 1_000)) }, { locale });
  }
  return String(total);
}

/**
 * Shared second→label formatter for the home surfaces. `compact` renders coarse
 * `2h 5m` / `12m` spans (pulse insights); `clock` renders zero-padded live
 * timers `1h 05m` / `3m 09s` (Working Now).
 */
export function formatHomeDurationSeconds(
  totalSeconds: number,
  style: "compact" | "clock",
  locale: Locale = getLocale()
): string {
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  if (style === "compact") {
    return hours > 0
      ? m.dashboard_hours_h_minutes_m({ hours, minutes }, { locale })
      : m.dashboard_minutes_m({ minutes }, { locale });
  }
  if (totalSeconds >= 3600) {
    return m.dashboard_hours_h_value_m(
      { hours, value: String(minutes).padStart(2, "0") },
      { locale }
    );
  }
  const seconds = totalSeconds % 60;
  return m.dashboard_minutes_m_value_s(
    { minutes, value: String(seconds).padStart(2, "0") },
    { locale }
  );
}
