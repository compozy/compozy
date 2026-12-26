import { describe, expect, it, vi } from "vitest";

import { createNativeSpeechEngine, selectLocalSpeechVoice } from "../session-speech-native";
import type { SpeechPreferences } from "../session-speech-types";

function voice(uri: string, lang: string, localService: boolean): SpeechSynthesisVoice {
  return { voiceURI: uri, name: uri, lang, localService, default: false };
}
const prefs: SpeechPreferences = {
  version: 1,
  mode: "local",
  voiceURI: null,
  language: null,
  rate: 1.25,
};

describe("on-device speech", () => {
  it("rejects network voices and unrelated languages", () => {
    const remote = voice("remote", "pt-BR", false);
    const english = voice("english", "en-US", true);
    const portuguese = voice("portuguese", "pt-PT", true);
    expect(selectLocalSpeechVoice([remote, english], prefs, "pt-BR")).toBeNull();
    expect(selectLocalSpeechVoice([remote, english, portuguese], prefs, "pt-BR")).toBe(portuguese);
    expect(
      selectLocalSpeechVoice(
        [remote, english, portuguese],
        { ...prefs, voiceURI: "remote" },
        "pt-BR"
      )
    ).toBe(portuguese);
  });

  it("uses the selected local voice and fences events after cancellation", () => {
    const local = voice("local", "pt-BR", true);
    const utterance = {} as SpeechSynthesisUtterance;
    const speak = vi.fn();
    const cancel = vi.fn();
    const pause = vi.fn();
    const resume = vi.fn();
    const synth = {
      getVoices: () => [local],
      speak,
      cancel,
      pause,
      resume,
    } as unknown as SpeechSynthesis;
    const events = { onStarted: vi.fn(), onEnded: vi.fn(), onError: vi.fn() };
    const abort = new AbortController();
    const engine = createNativeSpeechEngine(synth, () => utterance, "pt-BR");
    const handle = engine.startSegment({ index: 0, text: "Oi." }, prefs, abort.signal, events);
    expect(speak).toHaveBeenCalledWith(utterance);
    expect(utterance.voice).toBe(local);
    expect(utterance.lang).toBe("pt-BR");
    expect(utterance.rate).toBe(1.25);
    handle.pause();
    handle.resume();
    expect(pause).toHaveBeenCalledOnce();
    expect(resume).toHaveBeenCalledOnce();
    abort.abort();
    expect(cancel).toHaveBeenCalledOnce();
    expect(utterance.onend).toBeNull();
    expect(events.onEnded).not.toHaveBeenCalled();
  });
});
