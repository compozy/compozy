import type { Locale } from "@compozy/i18n";

const plurals = new Map<Locale, Intl.PluralRules>();

/** Selects the singular sentence of a count. Portuguese also uses it for zero. */
export function isSingular(count: number, locale: Locale): boolean {
  const rules = plurals.get(locale) ?? new Intl.PluralRules(locale);
  plurals.set(locale, rules);
  return rules.select(count) === "one";
}
