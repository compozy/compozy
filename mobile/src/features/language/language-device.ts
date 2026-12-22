import {
  installLocaleDevice,
  localePreferenceKey,
  setLocalePreference,
  type LocalePreference,
} from "@compozy/i18n";
import { getLocales } from "expo-localization";
import { AppState } from "react-native";

import type { KeyValueStore } from "@/data/key-value-store";
import { haptic } from "@/lib/haptics";

/**
 * Gives `@compozy/i18n` the storage and the languages of the phone. Runs before the first render, so
 * the app never opens in the other language. The user can change the language of the phone only
 * outside the app, so each return to the app reads it again.
 */
export function applySavedLanguage(
  preferences: Pick<KeyValueStore, "getString" | "set">
): () => void {
  return installLocaleDevice({
    read: () => preferences.getString(localePreferenceKey) ?? null,
    write: preference => preferences.set(localePreferenceKey, preference),
    languages: () => getLocales().map(({ languageTag }) => languageTag),
    subscribe(listener) {
      const subscription = AppState.addEventListener("change", state => {
        if (state === "active") listener();
      });
      return () => subscription.remove();
    },
  });
}

/** Changes the language of the whole app at once. */
export function chooseLanguage(preference: LocalePreference): void {
  haptic("selection");
  setLocalePreference(preference);
}
