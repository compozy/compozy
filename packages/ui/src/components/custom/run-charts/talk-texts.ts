import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";

import { localeFormatter } from "../../../lib/locale-formatter";

const MAX_NAMES = 3;

const listFormat = new Map<Locale, Intl.ListFormat>();

/** "a, b and c" in the words of the language. */
export function namesText(names: readonly string[], locale: Locale): string {
  const shown =
    names.length > MAX_NAMES
      ? [
          ...names.slice(0, MAX_NAMES - 1),
          m.ui_trace_charts_more_names({ count: names.length - MAX_NAMES + 1 }, { locale }),
        ]
      : names;
  const format = listFormat.get(locale) ?? new Intl.ListFormat(locale, { type: "conjunction" });
  listFormat.set(locale, format);
  return format.format(shown);
}

const plurals = new Map<Locale, Intl.PluralRules>();
const numbers = localeFormatter(Intl.NumberFormat);

export function messageCountText(count: number, locale: Locale): string {
  const rules = plurals.get(locale) ?? new Intl.PluralRules(locale);
  plurals.set(locale, rules);
  const value = numbers(locale).format(count);
  return rules.select(count) === "one"
    ? m.ui_trace_charts_messages_one({ count: value }, { locale })
    : m.ui_trace_charts_messages_other({ count: value }, { locale });
}
