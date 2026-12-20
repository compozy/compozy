import { getLocale, isLocale, setLocalePreference } from "@compozy/i18n";

export function initializeBootLanguage() {
  const language = new URL(window.location.href).searchParams.get("locale");
  if (isLocale(language)) setLocalePreference(language);
  document.documentElement.lang = getLocale();
}
