import { useEffect, useMemo } from "react";
import { createStore, useSelector } from "@xstate/store-react";

import { nativeSpeechSynthesis } from "../lib/session-speech-native";
import { loadSpeechPreferences, speechPreferences } from "../lib/session-speech-preferences";

const EMPTY_VOICES: SpeechSynthesisVoice[] = [];
const deviceStore = createStore({
  context: { voices: EMPTY_VOICES },
  on: {
    refreshed: (_context, event: { voices: SpeechSynthesisVoice[] }) => ({ voices: event.voices }),
  },
});
let owners = 0;
let unbind: (() => void) | undefined;
function bindSpeechDevice() {
  if (owners++ === 0) {
    loadSpeechPreferences();
    const synth = nativeSpeechSynthesis();
    if (synth) {
      const refresh = () => {
        try {
          deviceStore.trigger.refreshed({
            voices: synth.getVoices().filter(voice => voice.localService === true),
          });
        } catch {
          deviceStore.trigger.refreshed({ voices: EMPTY_VOICES });
        }
      };
      refresh();
      synth.addEventListener("voiceschanged", refresh);
      unbind = () => synth.removeEventListener("voiceschanged", refresh);
    } else {
      deviceStore.trigger.refreshed({ voices: EMPTY_VOICES });
    }
  }
  return () => {
    if (--owners === 0) {
      unbind?.();
      unbind = undefined;
    }
  };
}

export function useSessionSpeechDevice() {
  const voices = useSelector(deviceStore, snapshot => snapshot.context.voices);
  const preferences = useSelector(speechPreferences, snapshot => snapshot.context);
  useEffect(bindSpeechDevice, []);
  return useMemo(() => ({ voices, preferences }), [voices, preferences]);
}
