import { getLocale, type Locale } from "@compozy/i18n";

const ZONE_READ_MS = 60_000;
let known = { offset: Number.NaN, readAt: 0, zone: "" };

/**
 * The time zone of the computer. A lookup costs more than a formatted date, so a list row only
 * compares the offset. Two zones can have the same offset today, so a minute also ends the reading.
 */
function currentTimeZone(): string {
  const now = new Date();
  const offset = now.getTimezoneOffset();
  const age = now.getTime() - known.readAt;
  if (offset !== known.offset || age < 0 || age >= ZONE_READ_MS) {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    known = { offset, readAt: now.getTime(), zone };
  }
  return known.zone;
}

/**
 * Each formatter has one entry per supported locale and time zone. A language switch reuses existing
 * entries. A date formatter keeps the zone of its creation, so a new zone needs a new formatter.
 */
export function localeFormatter<
  T extends Intl.NumberFormat | Intl.DateTimeFormat | Intl.ListFormat | Intl.PluralRules,
  Options,
>(Formatter: new (locale: Locale, options?: Options) => T, options?: NoInfer<Options>) {
  const cache = new Map<string, T>();
  return (locale = getLocale()): T => {
    const key = `${locale} ${currentTimeZone()}`;
    const existing = cache.get(key);
    if (existing) return existing;
    const formatter = new Formatter(locale, options);
    cache.set(key, formatter);
    return formatter;
  };
}
