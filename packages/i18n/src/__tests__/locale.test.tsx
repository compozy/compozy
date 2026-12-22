// @vitest-environment jsdom

import { act, cleanup, render } from "@testing-library/react";
import { renderToString } from "react-dom/server";
import { afterEach, describe, expect, it, vi } from "vitest";

import * as m from "@compozy/i18n/messages/runtime_language";
import {
  baseLocale,
  getLocale,
  getLocalePreference,
  getSystemLocale,
  installLocaleDevice,
  installLocaleRuntime,
  isLocale,
  isLocalePreference,
  locales,
  localeNames,
  localePreferenceKey,
  resolveLocale,
  setLocalePreference,
  type LocalePreference,
} from "../locale";
import { LocaleProvider, useLocale, useLocalePreference } from "../react";

function Editor() {
  const locale = useLocale();
  const language = useLocalePreference();
  return <input aria-label={m.runtime_language_selected({ language }, { locale })} />;
}

function SystemLabel() {
  const locale = useLocale();
  return <span>{m.runtime_language_system({}, { locale })}</span>;
}

function recordDesktopWrites() {
  let acknowledge!: () => void;
  const firstWrite = new Promise<void>(resolve => {
    acknowledge = resolve;
  });
  return { firstWrite, set: vi.fn(async () => acknowledge()) };
}

let dispose: (() => void) | undefined;
afterEach(() => {
  cleanup();
  dispose?.();
  dispose = undefined;
  vi.restoreAllMocks();
  setLocalePreference("system");
  localStorage.removeItem(localePreferenceKey);
  document.documentElement.removeAttribute("lang");
});

describe("Device language", () => {
  it("Should accept every registered self-name and reserve system for preferences", () => {
    expect(locales[0]).toBe(baseLocale);
    expect([...locales].sort()).toEqual(Object.keys(localeNames).sort());
    for (const language of locales) {
      expect(isLocale(language)).toBe(true);
      expect(isLocalePreference(language)).toBe(true);
      expect(localeNames[language].trim()).not.toBe("");
    }
    expect(isLocale("system")).toBe(false);
    expect(isLocale("constructor")).toBe(false);
    expect(isLocalePreference("system")).toBe(true);
    expect(isLocalePreference("unknown")).toBe(false);
    expect(isLocalePreference(null)).toBe(false);
  });

  it("Should match the first supported language and use English for unsupported languages", () => {
    expect(resolveLocale("system", ["es-MX", "pt-PT", "en"])).toBe("pt-BR");
    expect(resolveLocale("system", ["en-GB", "pt-BR"])).toBe("en");
    expect(resolveLocale("system", ["fr"])).toBe("en");
    expect(resolveLocale("en", ["pt-BR"])).toBe("en");
  });

  it("Should preserve the editor, focus and draft while translating the accessible name", () => {
    dispose = installLocaleRuntime();
    setLocalePreference("en");
    const view = render(<Editor />);
    const editor = view.getByRole("textbox", { name: "Language: en" }) as HTMLInputElement;
    editor.value = "Do not translate #102";
    editor.focus();
    act(() => setLocalePreference("pt-BR"));
    expect(view.getByRole("textbox", { name: "Idioma: pt-BR" })).toBe(editor);
    expect(editor.value).toBe("Do not translate #102");
    expect(document.activeElement).toBe(editor);
    expect(document.documentElement.lang).toBe("pt-BR");
    expect(localStorage.getItem(localePreferenceKey)).toBe("pt-BR");
    expect(m.runtime_language_system()).toBe("Sistema");
    expect(m.runtime_language_system({}, { locale: "en" })).toBe("System");
    expect(getLocale()).toBe("pt-BR");
  });

  it.each([
    ["en", "pt-BR", "System", "Sistema"],
    ["pt-BR", "en", "Sistema", "System"],
  ] as const)(
    "Should hydrate and update the %s route independently of the device",
    (route, device, label, next) => {
      setLocalePreference(device);
      const page = (
        <LocaleProvider locale={route}>
          <SystemLabel />
        </LocaleProvider>
      );
      const container = document.body.appendChild(document.createElement("div"));
      container.innerHTML = renderToString(page);
      const rendered = container.firstChild;
      expect(rendered?.textContent).toBe(label);
      const onRecoverableError = vi.fn();
      const view = render(page, { container, hydrate: true, onRecoverableError });
      expect(onRecoverableError).not.toHaveBeenCalled();
      expect(container.firstChild).toBe(rendered);
      expect(container.textContent).toBe(label);
      expect(getLocale()).toBe(device);
      expect(getLocalePreference()).toBe(device);
      view.rerender(
        <LocaleProvider locale={device}>
          <SystemLabel />
        </LocaleProvider>
      );
      expect(rendered?.textContent).toBe(next);
      act(() => setLocalePreference(route));
      expect(rendered?.textContent).toBe(next);
    }
  );

  it("Should follow system changes, peer preferences and storage resets until disposal", () => {
    const languages = vi.spyOn(window.navigator, "languages", "get").mockReturnValue(["en"]);
    setLocalePreference("system");
    dispose = installLocaleRuntime();
    languages.mockReturnValue(["pt-BR"]);
    window.dispatchEvent(new Event("languagechange"));
    expect(document.documentElement.lang).toBe("pt-BR");
    window.dispatchEvent(new StorageEvent("storage", { key: localePreferenceKey, newValue: "en" }));
    window.dispatchEvent(new Event("languagechange"));
    expect(document.documentElement.lang).toBe("en");
    window.dispatchEvent(new StorageEvent("storage", { key: null }));
    expect(getLocalePreference()).toBe("system");
    expect(document.documentElement.lang).toBe("pt-BR");
    dispose();
    languages.mockReturnValue(["en"]);
    window.dispatchEvent(new Event("languagechange"));
    expect(document.documentElement.lang).toBe("pt-BR");
  });

  it("Should use English when the device reports no language", () => {
    vi.spyOn(window.navigator, "languages", "get").mockReturnValue([]);
    vi.spyOn(window.navigator, "language", "get").mockReturnValue(undefined as unknown as string);
    expect(getSystemLocale()).toBe("en");
  });

  it("Should take the choice, the languages and their changes from an installed device", () => {
    setLocalePreference("en");
    let stored: string | null = null;
    let languages = ["pt-BR"];
    let changed = () => undefined as void;
    dispose = installLocaleDevice({
      read: () => stored,
      write: value => {
        stored = value;
      },
      languages: () => languages,
      subscribe: listener => {
        changed = listener;
        return () => undefined;
      },
    });
    expect(getLocalePreference()).toBe("system");
    expect(getLocale()).toBe("pt-BR");
    languages = ["en-US"];
    changed();
    expect(getLocale()).toBe("en");
    setLocalePreference("pt-BR");
    expect(stored).toBe("pt-BR");
    expect(getSystemLocale()).toBe("en");
    // The choice of the phone never reaches the browser storage.
    expect(localStorage.getItem(localePreferenceKey)).toBe("en");
  });

  it("Should keep a selection in memory when the device denies storage", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("Denied", "SecurityError");
    });
    setLocalePreference("pt-BR");
    expect(getLocale()).toBe("pt-BR");
  });

  it("Should restore the native preference after the daemon changes port", async () => {
    setLocalePreference("en");
    const { firstWrite, set } = recordDesktopWrites();
    dispose = installLocaleRuntime({ get: async () => "pt-BR", set });
    await firstWrite;
    expect(set).toHaveBeenCalledWith("pt-BR", "pt-BR");
    expect(document.documentElement.lang).toBe("pt-BR");
    expect(localStorage.getItem(localePreferenceKey)).toBe("pt-BR");
    setLocalePreference("en");
    expect(set).toHaveBeenLastCalledWith("en", "en");
  });

  it("Should discard a delayed native preference even when the user confirms the current value", async () => {
    setLocalePreference("en");
    let resolve!: (preference: LocalePreference) => void;
    const load = new Promise<LocalePreference>(complete => {
      resolve = complete;
    });
    const { firstWrite, set } = recordDesktopWrites();
    dispose = installLocaleRuntime({ get: () => load, set });
    setLocalePreference("en");
    resolve("pt-BR");
    await firstWrite;
    expect(set).toHaveBeenCalledWith("en", "en");
    expect(getLocalePreference()).toBe("en");
  });
});
