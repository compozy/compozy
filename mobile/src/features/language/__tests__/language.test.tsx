// Invariant: the language of the phone app is the choice of the user, or the language of the phone.
// Owning layer: the phone device of @compozy/i18n and the language sheet. The package suite owns the
// match of a language tag and the browser device.
import { getLocale, localePreferenceKey, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen } from "@testing-library/react-native";
import { getLocales, type Locale } from "expo-localization";
import { AppState } from "react-native";

import { createMemoryStore } from "@/data/key-value-store";

import { applySavedLanguage } from "../language-device";
import { LanguageSheet } from "../language-sheet";

jest.mock("expo-localization", () => ({ getLocales: jest.fn() }));

const phoneLanguage = (languageTag: string) =>
  jest.mocked(getLocales).mockReturnValue([{ languageTag } as Locale]);

let uninstall = () => undefined as void;

beforeEach(() => phoneLanguage("en-US"));

afterEach(() => {
  setLocalePreference("system");
  uninstall();
  jest.restoreAllMocks();
});

describe("app language", () => {
  it("Should change the words at once and use the choice again at the next launch", async () => {
    const preferences = createMemoryStore();
    uninstall = applySavedLanguage(preferences);
    const onDone = jest.fn();
    await render(<LanguageSheet onDone={onDone} />);
    expect(screen.getByRole("radio", { name: "System, English" })).toBeChecked();

    await fireEvent.press(screen.getByRole("radio", { name: "Português (Brasil)" }));
    expect(onDone).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("header", { name: "Idioma" })).toBeOnTheScreen();
    expect(screen.getByRole("radio", { name: "Português (Brasil)" })).toBeChecked();

    expect(preferences.getString(localePreferenceKey)).toBe("pt-BR");
    uninstall();
    uninstall = applySavedLanguage(preferences);
    expect(getLocale()).toBe("pt-BR");
  });

  it("Should follow the phone when its language changes while the app is away", async () => {
    const listen = jest.spyOn(AppState, "addEventListener");
    uninstall = applySavedLanguage(createMemoryStore());
    expect(getLocale()).toBe("en");

    phoneLanguage("pt-BR");
    const [, onChange] = listen.mock.calls.at(-1)!;
    await act(() => onChange("active"));
    expect(getLocale()).toBe("pt-BR");
  });
});
