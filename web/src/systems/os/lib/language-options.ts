import { locales, localeNames, type Locale, type LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";

export function languageOptions(locale: Locale) {
  return [
    { value: "system", label: m.shell_language_system({}, { locale }) },
    ...locales.map(value => ({ value, label: localeNames[value] })),
  ] satisfies { value: LocalePreference; label: string }[];
}
