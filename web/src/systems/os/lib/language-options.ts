import {
  locales,
  localeNames,
  resolveLocale,
  type Locale,
  type LocalePreference,
} from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_language";

export interface LanguageOption {
  value: LocalePreference;
  label: string;
  locale?: Locale;
  code?: string;
  keywords: readonly string[];
}

const LOCALE_META: Record<Locale, { code: string; keywords: readonly string[] }> = {
  en: {
    code: "EN",
    keywords: [
      "English",
      "en",
      "en-US",
      "US",
      "USA",
      "United States",
      "Inglês",
      "Ingles",
      "Estados Unidos",
    ],
  },
  "pt-BR": {
    code: "PT-BR",
    keywords: [
      "Português (Brasil)",
      "Portugues",
      "pt-BR",
      "pt",
      "BR",
      "Brasil",
      "Brazil",
      "Portuguese",
    ],
  },
};

export function resolveDeviceLocale(): Locale {
  if (typeof window === "undefined") return resolveLocale("system", []);
  const { languages, language } = window.navigator;
  return resolveLocale("system", languages?.length ? languages : [language]);
}

export function subscribeDeviceLocale(listener: () => void): () => void {
  if (typeof window === "undefined") return () => {};
  window.addEventListener("languagechange", listener);
  return () => window.removeEventListener("languagechange", listener);
}

export function localeLanguageOptions(): LanguageOption[] {
  return locales.map(value => ({
    value,
    label: localeNames[value],
    locale: value,
    code: LOCALE_META[value].code,
    keywords: LOCALE_META[value].keywords,
  }));
}

export function systemLanguageOption(locale: Locale, deviceLocale: Locale): LanguageOption {
  const systemLabel = m.shell_language_system({}, { locale });
  return {
    value: "system",
    label: systemLabel,
    keywords: [
      systemLabel,
      "system",
      "sistema",
      "auto",
      "device",
      "dispositivo",
      localeNames[deviceLocale],
      ...LOCALE_META[deviceLocale].keywords,
    ],
  };
}

export function languageOptions(locale: Locale): LanguageOption[] {
  return [...localeLanguageOptions(), systemLanguageOption(locale, resolveDeviceLocale())];
}

export function languageTriggerLabel(preference: LocalePreference, locale: Locale): string {
  return preference === "system"
    ? m.shell_language_system({}, { locale })
    : localeNames[preference];
}

export function languageTooltipText(preference: LocalePreference, locale: Locale): string {
  const label = m.shell_language_label({}, { locale });
  const language =
    preference === "system"
      ? m.shell_language_system_resolved(
          {
            system: m.shell_language_system({}, { locale }),
            language: localeNames[locale],
          },
          { locale }
        )
      : localeNames[preference];
  return m.shell_language_tooltip({ label, language }, { locale });
}
