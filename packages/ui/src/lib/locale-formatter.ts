import { getLocale, type Locale } from "@compozy/i18n";

// Each formatter has one entry per supported locale. A language switch reuses existing entries.
export function localeFormatter<T extends Intl.NumberFormat | Intl.DateTimeFormat, Options>(
  Formatter: new (locale: Locale, options?: Options) => T,
  options?: NoInfer<Options>
) {
  const cache = new Map<Locale, T>();
  return (locale = getLocale()): T => {
    const existing = cache.get(locale);
    if (existing) return existing;
    const formatter = new Formatter(locale, options);
    cache.set(locale, formatter);
    return formatter;
  };
}
