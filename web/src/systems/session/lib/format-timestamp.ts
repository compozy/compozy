import { getLocale, type Locale } from "@compozy/i18n";
// Shared locale-aware timestamp formatting for session surfaces (the message
// hover toolbar and the inspector trace both render turn times). Both helpers
// guard against non-finite / non-positive input so a message with no derivable
// timestamp renders nothing rather than "Invalid Date".

/** Compact `HH:MM` label rendered inline next to the copy affordance. */
export function formatMessageTimestamp(ms: number, locale: Locale = getLocale()): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  return new Date(ms).toLocaleTimeString(locale, {
    hour: "2-digit",
    hourCycle: "h23",
    minute: "2-digit",
  });
}

/** Fuller `Mon D, YYYY, HH:MM:SS` form surfaced through the hover `title`. */
export function formatMessageTimestampFull(ms: number, locale: Locale): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  return new Date(ms).toLocaleString(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    hourCycle: "h23",
    minute: "2-digit",
    second: "2-digit",
  });
}
