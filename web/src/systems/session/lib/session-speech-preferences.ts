import { createStore } from "@xstate/store";

import type { SpeechPreferences } from "./session-speech-types";

const STORAGE_KEY = "compozy.speech.playback";
export const SPEECH_RATES = [0.75, 1, 1.25, 1.5] as const;
export const DEFAULT_SPEECH_PREFERENCES: SpeechPreferences = {
  version: 1,
  mode: "local",
  voiceURI: null,
  language: null,
  rate: 1,
};
function validLanguage(value: unknown): string | null {
  if (typeof value !== "string" || !/^[a-z]{2,8}(?:-[a-z0-9]{1,8})*$/i.test(value)) return null;
  try {
    // Reject structurally invalid tags before they can reach Intl.Segmenter.
    Intl.getCanonicalLocales(value);
    return value;
  } catch {
    return null;
  }
}

export function normalizeSpeechPreferences(value: unknown): SpeechPreferences {
  if (!value || typeof value !== "object" || !("version" in value) || value.version !== 1)
    return DEFAULT_SPEECH_PREFERENCES;
  const candidate = value as Partial<SpeechPreferences>;
  return {
    ...DEFAULT_SPEECH_PREFERENCES,
    voiceURI:
      typeof candidate.voiceURI === "string" && candidate.voiceURI.length > 0
        ? candidate.voiceURI
        : null,
    language: validLanguage(candidate.language),
    rate: SPEECH_RATES.find(rate => rate === candidate.rate) ?? 1,
  };
}
export const speechPreferences = createStore({
  context: DEFAULT_SPEECH_PREFERENCES,
  on: { changed: (_context, event: { preferences: SpeechPreferences }) => event.preferences },
});
let hydrated = false;

export function loadSpeechPreferences() {
  if (hydrated) return;
  hydrated = true;
  try {
    const value = window.localStorage.getItem(STORAGE_KEY);
    if (value)
      speechPreferences.trigger.changed({
        preferences: normalizeSpeechPreferences(JSON.parse(value)),
      });
  } catch {
    // Storage is optional; defaults remain usable.
  }
}
export function saveSpeechPreferences(patch: Partial<SpeechPreferences>) {
  loadSpeechPreferences();
  const preferences = normalizeSpeechPreferences({
    ...speechPreferences.getSnapshot().context,
    ...patch,
  });
  speechPreferences.trigger.changed({ preferences });
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(preferences));
  } catch {
    // Keep device choices in memory if storage is unavailable.
  }
}
