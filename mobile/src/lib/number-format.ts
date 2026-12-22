import type { Locale } from "@compozy/i18n";

// A formatter is slow to make, and one screen can show hundreds of numbers.
const formatters = new Map<string, Intl.NumberFormat>();

/** The number formatter of a language and its options. Equal requests share one formatter. */
export function numberFormat(
  locale: Locale,
  options?: Intl.NumberFormatOptions
): Intl.NumberFormat {
  const key = JSON.stringify([locale, options]);
  let formatter = formatters.get(key);
  if (!formatter) {
    formatter = new Intl.NumberFormat(locale, options);
    formatters.set(key, formatter);
  }
  return formatter;
}
