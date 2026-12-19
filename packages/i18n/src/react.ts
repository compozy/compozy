"use client";

import { useSyncExternalStore } from "react";

import {
  getLocale,
  getLocalePreference,
  subscribeLocale,
  type Locale,
  type LocalePreference,
} from "./locale";

export function useLocale(): Locale {
  return useSyncExternalStore<Locale>(subscribeLocale, getLocale, () => "en");
}

export function useLocalePreference(): LocalePreference {
  return useSyncExternalStore<LocalePreference>(
    subscribeLocale,
    getLocalePreference,
    () => "system"
  );
}
