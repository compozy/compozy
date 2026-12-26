import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
export interface JournalRange {
  preset?: string;
  since?: string;
  until?: string;
}

export function journalPreset(label: string, now = new Date()): JournalRange {
  const start = new Date(now);
  if (label === "Last hour") start.setTime(now.getTime() - 3600000);
  else {
    start.setHours(0, 0, 0, 0);
    if (label === "Last 7 days") start.setDate(start.getDate() - 6);
    if (label === "Yesterday") {
      const until = new Date(start.getTime() - 1).toISOString();
      start.setDate(start.getDate() - 1);
      return { preset: label, since: start.toISOString(), until };
    }
  }
  return { preset: label, since: start.toISOString(), until: undefined };
}
export function rangeLabel(range: JournalRange, locale: Locale = getLocale()) {
  switch (range.preset) {
    case "Last hour":
      return m.browser_last_hour({}, { locale });
    case "Today":
      return m.browser_today({}, { locale });
    case "Yesterday":
      return m.browser_yesterday({}, { locale });
    case "Last 7 days":
      return m.browser_last_7_days({}, { locale });
    default:
      if (range.preset) return range.preset;
  }
  if (!range.since && !range.until) return m.browser_time({}, { locale });
  const format = (date: string) =>
    new Date(date).toLocaleString(locale, {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      hourCycle: "h23",
      minute: "2-digit",
    });
  return [
    range.since ? format(range.since) : m.browser_start({}, { locale }),
    range.until ? format(range.until) : m.browser_now({}, { locale }),
  ].join(" – ");
}
