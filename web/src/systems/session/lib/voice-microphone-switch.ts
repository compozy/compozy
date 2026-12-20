import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
import { type LevelProbe, openLevelProbe } from "./voice-dictation-parts";
import { getFallbackMicrophoneNotice, microphoneErrorMessage } from "./voice-dictation-support";
import type { MicrophoneSwitchResult, Part, VoiceDictationPhase } from "./voice-dictation-types";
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
  /** Counts switch requests; only the newest one is applied. */
  request: Ref<number>;
  /** Changes with each dictation; a request from an earlier one is never applied. */
  attempt: Ref<number>;
  /** Set once the dictation was left, as when the composer unmounts. */
  cancelled: Ref<boolean>;
  /** The recorder Finish is stopping; no new part may start once it is set. */
  finishing: Ref<MediaRecorder | null>;
  showStream: (media: MediaStream) => void;
  watchTracks: (media: MediaStream) => void;
  /** False when the new part could not start; the current one then keeps recording. */
  cutPart: (part: Part, media: MediaStream) => boolean;
  /** The switch failed and the dictation goes on with the previous microphone. */
  onWarning: (message: string) => void;
  onNotice: (message: string) => void;
}

/**
 * Remembers `id` and, while recording or paused, moves the dictation to that microphone: the part
 * recorded so far is cut and transcribed, and the old microphone is freed once that part stops.
 */
export async function switchMicrophone(
  id: string,
  target: MicrophoneSwitchTarget
): Promise<MicrophoneSwitchResult> {
  const capturing = () =>
    (target.phase.current === "recording" || target.phase.current === "paused") &&
    target.finishing.current === null;
  if (target.part.current === null || target.stream.current === null || !capturing()) {
    saveMicrophoneId(id);
    return id;
  }
  target.request.current += 1;
  const request = target.request.current;
  const attempt = target.attempt.current;
  const moot = () =>
    target.cancelled.current ||
    attempt !== target.attempt.current ||
    request !== target.request.current ||
    !capturing();
  let opened: Awaited<ReturnType<typeof openMicrophone>>;
  try {
    opened = await openMicrophone(id);
  } catch (error) {
    if (moot()) return undefined;
    target.onWarning(microphoneErrorMessage(error, getLocale()));
    return null;
  }
  const { media, fellBack } = opened;
  // A part cut meanwhile is fine: the switch applies to whichever part is recording now.
  const part = target.part.current;
  const previous = target.stream.current;
  if (moot() || part === null || previous === null) {
    stopTracks(media);
    return undefined;
  }
  part.release = () => stopTracks(previous);
  if (!target.cutPart(part, media)) {
    part.release = undefined;
    stopTracks(media);
    target.onWarning(
      m.composer_states_could_not_record_from_that_microphone_still_recording(
        {},
        { locale: getLocale() }
      )
    );
    return null;
  }
  saveMicrophoneId(fellBack ? "" : id);
  for (const track of previous.getTracks()) track.onended = null;
  target.stream.current = media;
  target.probe.current?.close();
  target.probe.current = openLevelProbe(media);
  target.watchTracks(media);
  target.showStream(media);
  if (target.phase.current === "paused") target.recorder.current?.pause();
  if (fellBack) target.onNotice(getFallbackMicrophoneNotice({}, { locale: getLocale() }));
  return fellBack ? "" : id;
}
