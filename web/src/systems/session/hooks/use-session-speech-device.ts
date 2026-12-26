import { useEffect, useState } from "react";
import { useSelector } from "@xstate/store-react";

import { nativeSpeechSynthesis } from "../lib/session-speech-native";
import { loadSpeechPreferences, speechPreferences } from "../lib/session-speech-preferences";

const EMPTY_VOICES: SpeechSynthesisVoice[] = [];
export function useSessionSpeechDevice() {
  const [voices, setVoices] = useState(EMPTY_VOICES);
  const preferences = useSelector(speechPreferences, snapshot => snapshot.context);
  useEffect(() => {
    loadSpeechPreferences();
    const synth = nativeSpeechSynthesis();
    if (!synth) return;
    const refresh = () => {
      try {
        setVoices(synth.getVoices().filter(voice => voice.localService === true));
      } catch {
        setVoices(EMPTY_VOICES);
      }
    };
    refresh();
    synth.addEventListener("voiceschanged", refresh);
    return () => synth.removeEventListener("voiceschanged", refresh);
  }, []);
  return { voices, preferences };
}
