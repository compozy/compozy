import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
/** Compact token counts for KPI and chart figures: 1.4M, 2M, 320K, 950. */
export function formatHomeTokens(total: number, locale: Locale): string {
  if (total >= 1_000_000) {
    const millions = total / 1_000_000;
    return m.dashboard_value_m(
      {
        value: millions.toLocaleString(locale, { maximumFractionDigits: 1, useGrouping: false }),
      },
      { locale }
    );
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
