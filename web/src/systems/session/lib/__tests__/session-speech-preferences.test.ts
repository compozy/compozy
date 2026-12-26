import { describe, expect, it } from "vitest";

import {
  DEFAULT_SPEECH_PREFERENCES,
  normalizeSpeechPreferences,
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
});
