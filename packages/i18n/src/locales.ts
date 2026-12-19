// The first entry owns the base messages. Order also resolves language-only matches.
export const locales = ["en", "pt-BR"] as const;
export type Locale = (typeof locales)[number];
export type LocalePreference = Locale | "system";
export const baseLocale = locales[0];
export const localeNames: Readonly<Record<Locale, string>> = {
  en: "English",
  "pt-BR": "Português (Brasil)",
};

export function isLocale(value: unknown): value is Locale {
  return locales.some(locale => value === locale);
}

export function isLocalePreference(value: unknown): value is LocalePreference {
  return value === "system" || isLocale(value);
}

export function resolveLocale(preference: LocalePreference, languages: readonly string[]): Locale {
  if (preference !== "system") return preference;
  for (const language of languages) {
    const tag = language.toLowerCase();
    const exact = locales.find(locale => locale.toLowerCase() === tag);
    if (exact) return exact;
    const primary = tag.split("-")[0];
    const supported = locales.find(locale => locale.split("-")[0] === primary);
    if (supported) return supported;
  }
  return baseLocale;
}
