import { describe, expect, it, vi } from "vitest";

import {
  DEFAULT_SPEECH_PREFERENCES,
  normalizeSpeechPreferences,
  loadSpeechPreferences,
  saveSpeechPreferences,
  speechPreferences,
} from "../session-speech-preferences";

describe("device speech preferences", () => {
  it("restores only versioned, supported preferences", () => {
    expect(normalizeSpeechPreferences(null)).toEqual(DEFAULT_SPEECH_PREFERENCES);
    expect(normalizeSpeechPreferences({ version: 2, rate: 1.5 })).toEqual(
      DEFAULT_SPEECH_PREFERENCES
    );
    expect(
      normalizeSpeechPreferences({ version: 1, mode: "remote", rate: 12, voiceURI: "" })
    ).toEqual(DEFAULT_SPEECH_PREFERENCES);
    expect(
      normalizeSpeechPreferences({ version: 1, rate: 0.75, language: "pt-BR", voiceURI: "voice" })
    ).toEqual({
      version: 1,
      mode: "local",
      rate: 0.75,
      language: "pt-BR",
      voiceURI: "voice",
    });
  });
  it("rejects invalid locale tags that look valid but cannot be segmented", () => {
    expect(normalizeSpeechPreferences({ version: 1, language: "en-a" }).language).toBeNull();
  });

  it("keeps a failed storage write in memory when consumers remount", () => {
    const key = "compozy.speech.playback";
    const before = window.localStorage.getItem(key);
    window.localStorage.setItem(key, JSON.stringify({ version: 1, rate: 0.75 }));
    const write = vi.spyOn(Storage.prototype, "setItem");
    try {
      loadSpeechPreferences();
      expect(speechPreferences.getSnapshot().context.rate).toBe(0.75);
      write.mockImplementationOnce(() => {
        throw new Error("Storage unavailable");
      });
      saveSpeechPreferences({ rate: 1.5 });
      loadSpeechPreferences();
      expect(speechPreferences.getSnapshot().context.rate).toBe(1.5);
    } finally {
      write.mockRestore();
      if (before === null) window.localStorage.removeItem(key);
      else window.localStorage.setItem(key, before);
    }
  });
});
