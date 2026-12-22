import type { Locale } from "@compozy/i18n";

import { numberFormat } from "@/lib/number-format";
import { pluralForm, type PluralForm } from "@/lib/plural";

interface Options {
  locale: Locale;
}

/** A sentence of the catalog that takes no input. */
export type Message = (inputs: Record<string, never>, options: Options) => string;

type CountMessage = (inputs: { count: string | number }, options: Options) => string;

/** The complete sentence of a count, for each plural form. */
export type CountMessages = Readonly<Record<PluralForm, CountMessage>>;

export function formatCount(count: number, locale: Locale): string {
  return numberFormat(locale).format(count);
}

/** "1 file changed", "3 files changed". */
export function countText(messages: CountMessages, count: number, locale: Locale): string {
  return messages[pluralForm(count, locale)]({ count: formatCount(count, locale) }, { locale });
}
