import type { Locale, LocalePreference } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";

export function languageOptions(locale: Locale) {
  return [
    { value: "system", label: m.shell_language_system({}, { locale }) },
    { value: "en", label: m.shell_language_english({}, { locale }) },
    { value: "pt-BR", label: m.shell_language_portuguese({}, { locale }) },
  ] satisfies { value: LocalePreference; label: string }[];
}
