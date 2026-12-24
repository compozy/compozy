import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_run_charts";

import { localeFormatter } from "../../../../lib/locale-formatter";

const clockFormat = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const secondsClockFormat = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});
const dayFormat = localeFormatter(Intl.DateTimeFormat, { month: "short", day: "numeric" });
const decimalFormat = localeFormatter(Intl.NumberFormat, {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});
const compactFormat = localeFormatter(Intl.NumberFormat, {
  notation: "compact",
  maximumFractionDigits: 1,
});
const percentFormat = localeFormatter(Intl.NumberFormat, {
  style: "percent",
  maximumFractionDigits: 0,
});

const listFormats = new Map<Locale, Intl.ListFormat>();

/** A clock time in the reader's time zone (`16:19`). */
export function formatChartClock(at: number, locale: Locale): string {
  return Number.isFinite(at) ? clockFormat(locale).format(at) : "";
}

/** The text of an axis tick. The step sets the precision: seconds, minutes or days. */
export function formatChartTick(at: number, stepMs: number, locale: Locale): string {
  if (!Number.isFinite(at)) return "";
  if (stepMs < 60_000) return secondsClockFormat(locale).format(at);
  if (stepMs >= 86_400_000) return dayFormat(locale).format(at);
  return clockFormat(locale).format(at);
}

/** A length of time in at most two units (`4.2 s`, `38 s`, `12 min`, `1 h 5 min`, `2 d 3 h`). */
export function formatChartLength(ms: number, locale: Locale): string {
  const safe = Number.isFinite(ms) ? Math.max(0, ms) : 0;
  if (safe > 0 && safe < 9_950) {
    return m.ui_run_charts_seconds(
      { count: decimalFormat(locale).format(safe / 1_000) },
      { locale }
    );
  }
  const seconds = Math.round(safe / 1_000);
  if (seconds < 60) return m.ui_run_charts_seconds({ count: seconds }, { locale });
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return m.ui_run_charts_minutes({ count: minutes }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return minutes % 60 > 0
      ? m.ui_run_charts_hours_minutes({ hours, minutes: minutes % 60 }, { locale })
      : m.ui_run_charts_hours({ count: hours }, { locale });
  }
  return hours % 24 > 0
    ? m.ui_run_charts_days_hours({ days: Math.floor(hours / 24), hours: hours % 24 }, { locale })
    : m.ui_run_charts_days({ count: hours / 24 }, { locale });
}

/** A large count in short form (`840`, `48K`, `13.8M`). */
export function formatChartCount(value: number, locale: Locale): string {
  return compactFormat(locale).format(Number.isFinite(value) ? Math.max(0, value) : 0);
}

/** A part of a total. A part that is not zero never reads as 0%. */
export function formatChartShare(value: number, total: number, locale: Locale): string {
  const share = total > 0 && value > 0 ? value / total : 0;
  if (share > 0 && share < 0.01) return `<${percentFormat(locale).format(0.01)}`;
  return percentFormat(locale).format(share);
}

/** Names as one sentence part (`a, b, and c`). */
export function formatChartNames(names: readonly string[], locale: Locale): string {
  let format = listFormats.get(locale);
  if (!format) {
    format = new Intl.ListFormat(locale, { style: "long", type: "conjunction" });
    listFormats.set(locale, format);
  }
  return format.format(names);
}
