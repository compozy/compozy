import { type LevelProbe, openLevelProbe } from "./voice-dictation-parts";
import { microphoneErrorMessage } from "./voice-dictation-support";
import type { Part, VoiceDictationPhase } from "./voice-dictation-types";
import { openMicrophone, saveMicrophoneId, stopTracks } from "./voice-microphone";

interface Ref<T> {
  current: T;
}

/** The recording state a microphone switch reads and replaces; owned by the dictation hook. */
export interface MicrophoneSwitchTarget {
  part: Ref<Part | null>;
  stream: Ref<MediaStream | null>;
  phase: Ref<VoiceDictationPhase>;
  probe: Ref<LevelProbe | null>;
  recorder: Ref<MediaRecorder | null>;
  showStream: (media: MediaStream) => void;
  watchTracks: (media: MediaStream) => void;
  cutPart: (part: Part, media: MediaStream) => void;
  onError: (message: string) => void;
}

/**
 * Remembers `id` and, while recording or paused, moves the dictation to that microphone: the part
 * recorded so far is cut and transcribed, and the old microphone is freed once that part stops.
 */
export function switchMicrophone(id: string, target: MicrophoneSwitchTarget): void {
  saveMicrophoneId(id);
  const part = target.part.current;
  const previous = target.stream.current;
  const capturing = () => target.phase.current === "recording" || target.phase.current === "paused";
  if (part === null || previous === null || !capturing()) return;
  void openMicrophone(id)
    .then(({ media }) => {
      // Finished, discarded or cut meanwhile: the new microphone has nothing left to record.
      if (!capturing() || target.part.current !== part || target.stream.current !== previous) {
        stopTracks(media);
        return;
      }
      for (const track of previous.getTracks()) track.onended = null;
      part.release = () => stopTracks(previous);
      target.stream.current = media;
      target.probe.current?.close();
      target.probe.current = openLevelProbe(media);
      target.watchTracks(media);
      target.showStream(media);
      target.cutPart(part, media);
      if (target.phase.current === "paused") target.recorder.current?.pause();
    })
    .catch((error: unknown) => target.onError(microphoneErrorMessage(error)));
}
