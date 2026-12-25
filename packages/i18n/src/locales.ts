import registry from "./locale-registry.json" with { type: "json" };

export type Locale = keyof typeof registry.names;
export type LocalePreference = Locale | "system";
export const localeNames = Object.freeze(registry.names);

export function isLocale(value: unknown): value is Locale {
  return typeof value === "string" && Object.hasOwn(localeNames, value);
}

if (!isLocale(registry.base))
  throw new Error("Register the base language in locale-registry.json.");
export const baseLocale: Locale = registry.base;
// Keep the same fallback order for the browser, desktop and native catalog readers.
export const locales = Object.freeze([
  baseLocale,
  ...Object.keys(localeNames)
    .filter(isLocale)
    .filter(locale => locale !== baseLocale)
    .sort(),
]);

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
