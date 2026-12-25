import { useLayoutEffect, useRef, type RefObject } from "react";
import type { VoiceDictationOptions } from "../lib/voice-dictation-types";

// Recorder callbacks can outlive the render that created them.
export function useDictationCallbacks(callbacks: VoiceDictationOptions) {
  const callbacksRef = useRef(callbacks);
  useLayoutEffect(() => {
    callbacksRef.current = callbacks;
  });
  return callbacksRef;
}

export function watchMicrophoneTracks(
  media: MediaStream,
  microphoneLostRef: RefObject<boolean>,
  recorderRef: RefObject<MediaRecorder | null>
) {
  for (const track of media.getTracks()) {
    track.onended = () => {
      microphoneLostRef.current = true;
      const recorder = recorderRef.current;
      if (recorder && recorder.state !== "inactive") recorder.stop();
    };
  }
}
