export type Locale = "en" | "pt-BR";
export type LocalePreference = Locale | "system";
export const localePreferenceKey = "compozy.locale";

export function isLocale(value: unknown): value is Locale {
  return value === "en" || value === "pt-BR";
}

function readPreference(): LocalePreference {
  if (typeof window === "undefined") return "system";
  try {
    const value = window.localStorage.getItem(localePreferenceKey);
    return isLocale(value) ? value : "system";
  } catch {
    // Storage can be unavailable in private windows.
    return "system";
  }
}

export function resolveLocale(preference: LocalePreference, languages: readonly string[]): Locale {
  if (preference !== "system") return preference;
  for (const language of languages) {
    if (/^pt(?:-|$)/i.test(language)) return "pt-BR";
    if (/^en(?:-|$)/i.test(language)) return "en";
  }
  return "en";
}

function currentLocale(value: LocalePreference): Locale {
  if (typeof window === "undefined") return resolveLocale(value, []);
  const { languages, language } = window.navigator;
  return resolveLocale(value, languages?.length ? languages : [language]);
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
  if (!isLocale(value) && value !== "system") return;
  revision++;
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(localePreferenceKey, value);
    } catch {
      // Keep the choice in memory when the browser blocks storage.
    }
  }
  update(value);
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
  const onLanguageChange = () => update(preference);
  const onStorage = (event: StorageEvent) => {
    if (event.key !== null && event.key !== localePreferenceKey) return;
    if (event.storageArea && event.storageArea !== window.localStorage) return;
    revision++;
    update(isLocale(event.newValue) ? event.newValue : "system");
  };
  apply();
  const unsubscribe = subscribeLocale(apply);
  const disconnect = bridge && connectDesktop(bridge);
  window.addEventListener("languagechange", onLanguageChange);
  window.addEventListener("storage", onStorage);
  return () => {
    disconnect?.();
    unsubscribe();
    window.removeEventListener("languagechange", onLanguageChange);
    window.removeEventListener("storage", onStorage);
  };
}
