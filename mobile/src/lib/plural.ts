import type { Locale } from "@compozy/i18n";

export type PluralForm = "one" | "other";

/**
 * The plural form of a count, as `Intl.PluralRules` gives it on the desktop. Hermes has no
 * `Intl.PluralRules`. Portuguese uses the singular for 0 and for 1.
 */
export function pluralForm(count: number, locale: Locale): PluralForm {
  if (locale === "pt-BR") return Math.trunc(Math.abs(count)) <= 1 ? "one" : "other";
  return count === 1 ? "one" : "other";
}
