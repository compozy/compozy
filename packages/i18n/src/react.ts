"use client";

import {
  createContext,
  createElement,
  useContext,
  useSyncExternalStore,
  type ReactNode,
} from "react";

import {
  baseLocale,
  getLocale,
  getLocalePreference,
  subscribeLocale,
  type Locale,
  type LocalePreference,
} from "./locale";

const RouteLocale = createContext<Locale | undefined>(undefined);

export function LocaleProvider({ locale, children }: { locale: Locale; children: ReactNode }) {
  return createElement(RouteLocale.Provider, { value: locale }, children);
}

function ignoreDeviceChanges() {
  return () => undefined;
}

export function useLocale(): Locale {
  const route = useContext(RouteLocale);
  return useSyncExternalStore<Locale>(
    route === undefined ? subscribeLocale : ignoreDeviceChanges,
    route === undefined ? getLocale : () => route,
    () => route ?? baseLocale
  );
}

export function useLocalePreference(): LocalePreference {
  return useSyncExternalStore<LocalePreference>(
    subscribeLocale,
    getLocalePreference,
    () => "system"
  );
}
