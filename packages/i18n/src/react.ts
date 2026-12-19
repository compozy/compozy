"use client";

import { useSyncExternalStore } from "react";

import {
  baseLocale,
  getLocale,
  getLocalePreference,
  subscribeLocale,
  type Locale,
  type LocalePreference,
} from "./locale";

export function useLocale(): Locale {
  return useSyncExternalStore<Locale>(subscribeLocale, getLocale, () => baseLocale);
}

export function useLocalePreference(): LocalePreference {
  return useSyncExternalStore<LocalePreference>(
    subscribeLocale,
    getLocalePreference,
    () => "system"
  );
}
