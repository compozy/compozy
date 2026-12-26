import type { Locale } from "@compozy/i18n";
import { localeFormatter } from "@compozy/ui";

const lists = localeFormatter(Intl.ListFormat, { type: "conjunction" });
const plurals = localeFormatter(Intl.PluralRules);

/** Names in one sentence, as "Agents and Private". */
export const listText = (names: readonly string[], locale: Locale): string =>
  lists(locale).format(names);

export const pluralOf = (count: number, locale: Locale): Intl.LDMLPluralRule =>
  plurals(locale).select(count);
