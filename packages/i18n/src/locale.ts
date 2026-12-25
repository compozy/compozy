import { isLocalePreference, resolveLocale, type Locale, type LocalePreference } from "./locales";

export {
  baseLocale,
  isLocale,
  isLocalePreference,
  localeNames,
  locales,
  resolveLocale,
  type Locale,
  type LocalePreference,
} from "./locales";

export const localePreferenceKey = "compozy.locale";

/** Where the interface keeps the language choice and reads the languages of the system. */
export interface LocaleDevice {
  /** The stored choice, or null. An unknown value counts as "system". */
  read(): string | null;
  write(preference: LocalePreference): void;
  /** Language tags in the order of the user. */
  languages(): readonly string[];
  /** Calls the listener after the languages of the system can be different. */
  subscribe(listener: () => void): () => void;
}

/** The default device. A server has no choice and no languages, so it gets the base language. */
const browserDevice: LocaleDevice = {
  read: () =>
    typeof window === "undefined" ? null : window.localStorage.getItem(localePreferenceKey),
  write(preference) {
    if (typeof window !== "undefined") window.localStorage.setItem(localePreferenceKey, preference);
  },
  languages() {
    if (typeof window === "undefined") return [];
    // React Native has a window before the app installs its device, but no languages.
    const { languages, language }: Partial<Navigator> = window.navigator ?? {};
    if (languages?.length) return languages;
    return language ? [language] : [];
  },
  subscribe(listener) {
    window.addEventListener("languagechange", listener);
    return () => window.removeEventListener("languagechange", listener);
  },
};

let device = browserDevice;

function readPreference(): LocalePreference {
  try {
    const value = device.read();
    return isLocalePreference(value) ? value : "system";
  } catch {
    // Storage can be unavailable in private windows.
    return "system";
  }
}

function currentLocale(value: LocalePreference): Locale {
  return resolveLocale(value, device.languages());
}

let revision = 0;
let preference = readPreference();
let locale = currentLocale(preference);
const listeners = new Set<() => void>();

export function getLocale(): Locale {
  return locale;
}

export function getLocalePreference(): LocalePreference {
  return preference;
}

/** The language that "system" gives now. */
export function getSystemLocale(): Locale {
  return currentLocale("system");
}

export function subscribeLocale(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

function update(value: LocalePreference) {
  const resolved = currentLocale(value);
  if (value === preference && resolved === locale) return;
  preference = value;
  locale = resolved;
  for (const listener of listeners) listener();
}

export function setLocalePreference(value: LocalePreference): void {
  if (!isLocalePreference(value)) return;
  revision++;
  try {
    device.write(value);
  } catch {
    // Keep the choice in memory when the browser blocks storage.
  }
  update(value);
}

/**
 * Replaces the browser as the device, for an app without a DOM. Call it before the first render: the
 * stored choice then applies at once. The returned function gives the browser its place back.
 */
export function installLocaleDevice(next: LocaleDevice): () => void {
  device = next;
  update(readPreference());
  const unsubscribe = next.subscribe(() => update(preference));
  return () => {
    unsubscribe();
    if (device === next) device = browserDevice;
  };
}

export interface DesktopLocaleBridge {
  get(): Promise<LocalePreference | null>;
  set(preference: LocalePreference, locale: Locale): Promise<void>;
}

// The desktop preference survives changes to the daemon port. A newer local choice wins.
function connectDesktop(bridge: DesktopLocaleBridge): () => void {
  let disposed = false;
  let unsubscribe: (() => void) | undefined;
  const initialRevision = revision;
  const sync = () => {
    void bridge.set(preference, locale).catch(error => {
      console.warn("Cannot save the desktop language.", error);
    });
  };
  void bridge
    .get()
    .catch(error => {
      console.warn("Cannot read the desktop language.", error);
      return null;
    })
    .then(stored => {
      if (disposed) return;
      if (stored !== null && revision === initialRevision && stored !== preference)
        setLocalePreference(stored);
      unsubscribe = subscribeLocale(sync);
      sync();
    });
  return () => {
    disposed = true;
    unsubscribe?.();
  };
}

/** Install once per application. A locale change preserves the mounted React tree. */
export function installLocaleRuntime(bridge?: DesktopLocaleBridge): () => void {
  const apply = () => {
    document.documentElement.lang = getLocale();
  };
  const onStorage = (event: StorageEvent) => {
    if (event.key !== null && event.key !== localePreferenceKey) return;
    if (event.storageArea && event.storageArea !== window.localStorage) return;
    revision++;
    update(isLocalePreference(event.newValue) ? event.newValue : "system");
  };
  apply();
  const unsubscribe = subscribeLocale(apply);
  const disconnect = bridge && connectDesktop(bridge);
  const unsubscribeLanguages = browserDevice.subscribe(() => update(preference));
  window.addEventListener("storage", onStorage);
  return () => {
    disconnect?.();
    unsubscribe();
    unsubscribeLanguages();
    window.removeEventListener("storage", onStorage);
  };
}
