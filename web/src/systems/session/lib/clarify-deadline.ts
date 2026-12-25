import { getLocale, type Locale } from "@compozy/i18n";

/**
 * Static, non-ticking deadline hint (absolute local time). The broker enforces the timeout server
 * side and emits a `timed_out` event; the client never runs a countdown.
 */
export function formatClarifyDeadline(
  deadline: string | null | undefined,
  locale: Locale = getLocale()
): string | null {
  if (!deadline) {
    return null;
  }
  const time = new Date(deadline);
  if (Number.isNaN(time.getTime())) {
    return null;
  }
  return time.toLocaleTimeString(locale, { hour: "2-digit", hourCycle: "h23", minute: "2-digit" });
}
