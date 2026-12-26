import type { SpeechEngine, SpeechPreferences } from "./session-speech-types";

export function selectLocalSpeechVoice(
  voices: readonly SpeechSynthesisVoice[],
  prefs: SpeechPreferences,
  locale: string
) {
  const local = voices.filter(voice => voice.localService === true);
  const language = (prefs.language || locale).toLowerCase();
  const matches = local.filter(
    voice => voice.lang.toLowerCase().split("-")[0] === language.split("-")[0]
  );
  return (
    matches.find(voice => voice.voiceURI === prefs.voiceURI) ??
    matches.find(voice => voice.lang.toLowerCase() === language) ??
    matches[0] ??
    null
  );
}

/** Never allow the platform to fall back to its default (possibly network) voice. */
export function createNativeSpeechEngine(
  synth: SpeechSynthesis,
  makeUtterance: (text: string) => SpeechSynthesisUtterance,
  locale: string
): SpeechEngine {
  return {
    startSegment(segment, prefs, signal, events) {
      const voice = selectLocalSpeechVoice(synth.getVoices(), prefs, locale);
      if (!voice || signal.aborted) {
        events.onError("unavailable");
        return { pause() {}, resume() {}, stop() {} };
      }
      const utterance = makeUtterance(segment.text);
      utterance.voice = voice;
      utterance.lang = voice.lang;
      utterance.rate = prefs.rate;
      let active = true;
      let started = false;
      let paused = false;
      let timer: ReturnType<typeof setTimeout> | undefined;
      const clean = () => {
        active = false;
        clearTimeout(timer);
        signal.removeEventListener("abort", stop);
        utterance.onstart = utterance.onend = utterance.onerror = null;
      };
      const stop = () => {
        if (!active) return;
        clean();
        synth.cancel();
        if (paused) synth.resume();
      };
      const watchdog = () => {
        clearTimeout(timer);
        timer = setTimeout(
          () => {
            if (!active) return;
            stop();
            events.onError("timeout");
          },
          started ? 120_000 : 10_000
        );
      };
      utterance.onstart = () => {
        if (!active) return;
        started = true;
        if (!paused) watchdog();
        events.onStarted();
      };
      utterance.onend = () => {
        if (!active) return;
        clean();
        if (paused) synth.resume();
        events.onEnded();
      };
      utterance.onerror = () => {
        if (!active) return;
        clean();
        if (paused) synth.resume();
        events.onError("failed");
      };
      signal.addEventListener("abort", stop, { once: true });
      watchdog();
      try {
        synth.speak(utterance);
      } catch {
        stop();
        events.onError("failed");
      }
      return {
        pause() {
          if (active && !paused) {
            paused = true;
            clearTimeout(timer);
            synth.pause();
          }
        },
        resume() {
          if (active && paused) {
            paused = false;
            watchdog();
            synth.resume();
          }
        },
        stop,
      };
    },
  };
}

export function nativeSpeechSynthesis(): SpeechSynthesis | null {
  try {
    return typeof window !== "undefined" && typeof window.SpeechSynthesisUtterance === "function"
      ? (window.speechSynthesis ?? null)
      : null;
  } catch {
    return null;
  }
}

/** Capture the current renderer locale for each newly started playback. */
export function nativeSpeechEngine(
  locale: string,
  preferences: SpeechPreferences
): SpeechEngine | null {
  const synth = nativeSpeechSynthesis();
  try {
    // Check the current list before the coordinator displaces the playing owner.
    // The engine still checks again for each segment; a device can change at any time.
    if (!synth || !selectLocalSpeechVoice(synth.getVoices(), preferences, locale)) return null;
    return createNativeSpeechEngine(synth, text => new SpeechSynthesisUtterance(text), locale);
  } catch {
    return null;
  }
}
