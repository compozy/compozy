import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import {
  isQuiet,
  partBytesMargin,
  isSound,
  LEVEL_SAMPLE_MS,
  newPart,
  type LevelProbe,
  openLevelProbe,
  shouldCutPart,
} from "../lib/voice-dictation-parts";
import {
  CHUNK_MS,
  DISCARD_UNDO_MS,
  MAX_RECORDING_MS,
  MIN_RECORDING_MS,
  microphoneErrorMessage,
  RECORDING_BITS_PER_SECOND,
  supportedRecordingType,
  untranscribedMessage,
  voiceRecordingSupported,
} from "../lib/voice-dictation-support";
import type {
  Part,
  VoiceDictation,
  VoiceDictationOptions,
  VoiceDictationPhase,
} from "../lib/voice-dictation-types";
import { openMicrophone, savedMicrophoneId, stopTracks } from "../lib/voice-microphone";
import { switchMicrophone } from "../lib/voice-microphone-switch";
import { VoicePartQueue, type VoicePartQueueResult } from "../lib/voice-part-queue";
import { useDictationClock } from "./use-dictation-clock";
import { usePendingDiscard } from "./use-pending-discard";

export type { VoiceDictation, VoiceDictationOptions, VoiceDictationPhase };

export { DISCARD_UNDO_MS, MAX_RECORDING_MS, MIN_RECORDING_MS, voiceRecordingSupported };

/**
 * Records dictation with MediaRecorder and sends it to the daemon, which forwards it to the
 * operator's speech-to-text endpoint. Long dictation is cut into parts at pauses and each part
 * is transcribed while recording continues, so finishing waits for the last part only. Each
 * part's final text reaches the draft once and never changes; no model runs here and nothing
 * reaches the agent: the text lands in the composer for review.
 */
export function useVoiceDictation({
  transcribe,
  maxBytes,
  onText,
  onProgress,
  onError,
  onNotice,
  onUntranscribed,
}: VoiceDictationOptions): VoiceDictation {
  const [phase, setPhase] = useState<VoiceDictationPhase>("idle");
  const { recordedMs, segmentStartedAt, recordedMsRef, setSegment, resetClock, elapsedNow } =
    useDictationClock();
  const [atLimit, setAtLimit] = useState(false);
  const [failedParts, setFailedParts] = useState(0);
  // Set while a finished dictation sits in the Undo window; its result waits here.
  const heldRef = useRef<{ result: VoicePartQueueResult | null } | null>(null);
  const [stream, setStream] = useState<MediaStream | null>(null);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const partRef = useRef<Part | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const probeRef = useRef<LevelProbe | null>(null);
  const levelTimerRef = useRef<number | null>(null);
  const quietSinceRef = useRef<number | null>(null);
  const cancelledRef = useRef(false);
  // Each start gets a number, so a late microphone answer only releases what it opened.
  const attemptRef = useRef(0);
  const phaseRef = useRef<VoiceDictationPhase>("idle");
  // Runs the cut rules from each chunk too: background tabs slow the level timer, not the chunks.
  const checkCutRef = useRef<() => void>(() => undefined);
  const microphoneLostRef = useRef(false);
  const {
    current: pendingDiscard,
    open: openDiscard,
    forget: forgetDiscard,
    settle: settlePendingDiscard,
    undo,
  } = usePendingDiscard();
  // A discarded recorder may still fire `stop` after a new dictation began; it must not touch it.
  const discardedRef = useRef(new WeakSet<MediaRecorder>());
  const callbacksRef = useRef({ onText, onProgress, onError, onNotice, onUntranscribed });
  // The recorder callbacks outlive the render that created them; read the newest handlers.
  useLayoutEffect(() => {
    callbacksRef.current = { onText, onProgress, onError, onNotice, onUntranscribed };
  });

  const resetDictationClock = useCallback(() => {
    resetClock();
    setAtLimit(false);
    setFailedParts(0);
  }, [resetClock]);

  const enterPhase = useCallback((next: VoiceDictationPhase) => {
    phaseRef.current = next;
    setPhase(next);
  }, []);

  const releaseMicrophone = useCallback(() => {
    if (levelTimerRef.current !== null) window.clearInterval(levelTimerRef.current);
    levelTimerRef.current = null;
    probeRef.current?.close();
    probeRef.current = null;
    for (const track of streamRef.current?.getTracks() ?? []) track.stop();
    streamRef.current = null;
    recorderRef.current = null;
    partRef.current = null;
    setStream(null);
  }, []);

  const optionsRef = useRef({ transcribe });
  const finishRef = useRef<(result: VoicePartQueueResult) => void>(() => undefined);
  const queueRef = useRef<VoicePartQueue | null>(null);
  /** The dictation's parts; created on first use and kept for the hook's lifetime. */
  const partQueue = useCallback(() => {
    queueRef.current ??= new VoicePartQueue({
      transcribe: (recording, signal) => optionsRef.current.transcribe(recording, signal),
      onProgress: (shown, parts) => {
        // Text only reaches the draft while the operator is still recording this dictation.
        const capturing = phaseRef.current === "recording" || phaseRef.current === "paused";
        if (capturing && shown !== "") callbacksRef.current.onProgress?.(shown, parts);
      },
      onDone: result => finishRef.current(result),
    });
    return queueRef.current;
  }, []);
  useLayoutEffect(() => {
    optionsRef.current = { transcribe };
    finishRef.current = result => {
      const held = heldRef.current;
      if (held !== null) {
        held.result = result;
        return;
      }
      const { text, parts, error, failed } = result;
      if (failed > 0) {
        // Nothing is finished while audio is still untranscribed: the operator decides.
        setFailedParts(failed);
        enterPhase("failed");
        callbacksRef.current.onUntranscribed?.(untranscribedMessage(failed, error));
        return;
      }
      enterPhase("idle");
      resetDictationClock();
      if (text !== "") callbacksRef.current.onText(text, parts);
      else callbacksRef.current.onError("No speech was recognized.");
    };
  });

  const pause = useCallback(() => {
    const recorder = recorderRef.current;
    if (phaseRef.current !== "recording" || recorder?.state !== "recording") return;
    recorder.pause();
    setSegment(false);
    enterPhase("paused");
  }, [enterPhase, setSegment]);

  const resume = useCallback(() => {
    const recorder = recorderRef.current;
    if (phaseRef.current !== "paused" || recorder?.state !== "paused") return;
    if (elapsedNow() >= MAX_RECORDING_MS || microphoneLostRef.current) return;
    recorder.resume();
    setSegment(true);
    enterPhase("recording");
  }, [elapsedNow, enterPhase, setSegment]);

  /** Starts recording a new part on the open microphone. */
  const beginPart = useCallback(
    (media: MediaStream) => {
      const mimeType = supportedRecordingType();
      const recorder = new MediaRecorder(media, {
        ...(mimeType ? { mimeType } : {}),
        audioBitsPerSecond: RECORDING_BITS_PER_SECOND,
      });
      const part = newPart(recorder, elapsedNow(), partQueue().open(), partQueue().token());
      const type = recorder.mimeType || mimeType || "audio/webm";
      recorder.ondataavailable = event => {
        if (event.data.size > 0) {
          part.chunks.push(event.data);
          part.bytes += event.data.size;
        }
        if (part.replaced || recorder.state !== "recording") return;
        // Cut before the daemon's ceiling rather than lose the part to a 413.
        if (maxBytes > 0 && part.bytes >= maxBytes - partBytesMargin(maxBytes)) part.cutNow = true;
        checkCutRef.current();
      };
      recorder.onstop = () => {
        const recording = new Blob(part.chunks, { type });
        if (part.replaced) {
          part.release?.();
          if (!discardedRef.current.has(recorder))
            partQueue().addPart(part, recording, part.endedAtMs);
          return;
        }
        if (recorderRef.current !== recorder) return;
        if (pendingDiscard()?.recorder === recorder) {
          // The microphone went away during the Undo window: the discard simply becomes final.
          forgetDiscard();
          discardedRef.current.add(recorder);
        }
        setSegment(false);
        releaseMicrophone();
        if (cancelledRef.current || discardedRef.current.has(recorder)) {
          partQueue().reset();
          enterPhase("idle");
          resetDictationClock();
          return;
        }
        if (recordedMsRef.current < MIN_RECORDING_MS) {
          partQueue().reset();
          callbacksRef.current.onError("Nothing was recorded.");
          enterPhase("idle");
          resetDictationClock();
          return;
        }
        if (microphoneLostRef.current) {
          callbacksRef.current.onNotice?.(
            "The microphone disconnected. Transcribing what was recorded."
          );
        }
        enterPhase("transcribing");
        partQueue().addPart(part, recording, recordedMsRef.current);
        partQueue().finish();
      };
      partRef.current = part;
      recorderRef.current = recorder;
      recorder.start(CHUNK_MS);
    },
    [
      elapsedNow,
      enterPhase,
      forgetDiscard,
      maxBytes,
      partQueue,
      pendingDiscard,
      recordedMsRef,
      releaseMicrophone,
      resetDictationClock,
      setSegment,
    ]
  );

  /** The new part starts before the old one stops (and the old one keeps going if it cannot). */
  const cutPart = useCallback(
    (part: Part, media: MediaStream) => {
      quietSinceRef.current = null;
      const endedAtMs = elapsedNow();
      beginPart(media);
      part.replaced = true;
      part.endedAtMs = endedAtMs;
      part.recorder.stop();
    },
    [beginPart, elapsedNow]
  );

  /** Watches the microphone level and cuts the part at the first pause once it is long enough. */
  const watchLevel = useCallback(() => {
    const part = partRef.current;
    const media = streamRef.current;
    if (part === null || media === null || phaseRef.current !== "recording") {
      quietSinceRef.current = null;
      return;
    }
    const now = Date.now();
    const level = probeRef.current?.read();
    if (level !== undefined) {
      if (level > 0) part.heard = true;
      // A hidden tab samples too rarely to call a part silent, so its parts are always sent.
      if (isSound(level) || document.hidden) part.voiced = true;
      if (!isQuiet(level)) quietSinceRef.current = null;
      else quietSinceRef.current ??= now;
    }
    const quietMs = quietSinceRef.current === null ? 0 : now - quietSinceRef.current;
    const atMax = elapsedNow() >= MAX_RECORDING_MS;
    if (!atMax && !part.cutNow && !shouldCutPart(elapsedNow() - part.startedAtMs, quietMs)) return;
    cutPart(part, media);
    if (!atMax) return;
    // At the limit what was said is transcribed now; the dictation waits paused, never finished.
    recorderRef.current?.pause();
    setSegment(false);
    setAtLimit(true);
    enterPhase("paused");
    callbacksRef.current.onNotice?.(
      `Dictation paused at the ${MAX_RECORDING_MS / 60_000} minute limit. Everything recorded is being transcribed; finish to add it to the draft.`
    );
  }, [cutPart, elapsedNow, enterPhase, setSegment]);
  useLayoutEffect(() => {
    checkCutRef.current = watchLevel;
  });

  /** An unplugged device ends the track; what was captured is still transcribed, not lost. */
  const watchTracks = useCallback((media: MediaStream) => {
    for (const track of media.getTracks()) {
      track.onended = () => {
        microphoneLostRef.current = true;
        const recorder = recorderRef.current;
        if (recorder && recorder.state !== "inactive") recorder.stop();
      };
    }
  }, []);

  const start = useCallback(() => {
    settlePendingDiscard();
    if (phaseRef.current !== "idle") return;
    if (!voiceRecordingSupported()) {
      callbacksRef.current.onError("Dictation needs a secure connection (https or localhost).");
      return;
    }
    cancelledRef.current = false;
    microphoneLostRef.current = false;
    attemptRef.current += 1;
    const attempt = attemptRef.current;
    const stale = () => cancelledRef.current || attempt !== attemptRef.current;
    partQueue().reset();
    resetDictationClock();
    enterPhase("requesting");
    void openMicrophone(savedMicrophoneId())
      .then(({ media, fellBack }) => {
        if (stale()) {
          stopTracks(media);
          return;
        }
        if (fellBack) {
          callbacksRef.current.onNotice?.(
            "The chosen microphone is not available. Recording from the system default."
          );
        }
        // Held before the recorder exists, so a recorder that fails to start still frees the mic.
        streamRef.current = media;
        probeRef.current = openLevelProbe(media);
        beginPart(media);
        watchTracks(media);
        levelTimerRef.current = window.setInterval(() => checkCutRef.current(), LEVEL_SAMPLE_MS);
        setStream(media);
        setSegment(true);
        enterPhase("recording");
      })
      .catch((error: unknown) => {
        // A discarded request or a left session ends quietly; only the current one reports.
        if (stale()) return;
        releaseMicrophone();
        partQueue().reset();
        enterPhase("idle");
        callbacksRef.current.onError(microphoneErrorMessage(error));
      });
  }, [
    beginPart,
    enterPhase,
    partQueue,
    releaseMicrophone,
    resetDictationClock,
    setSegment,
    settlePendingDiscard,
    watchTracks,
  ]);

  const switchToMicrophone = useCallback(
    (id: string) =>
      switchMicrophone(id, {
        part: partRef,
        stream: streamRef,
        phase: phaseRef,
        probe: probeRef,
        recorder: recorderRef,
        showStream: setStream,
        watchTracks,
        cutPart,
        onError: message => callbacksRef.current.onError(message),
      }),
    [cutPart, watchTracks]
  );

  const stop = useCallback(() => {
    const recorder = recorderRef.current;
    if (recorder && recorder.state !== "inactive") recorder.stop();
  }, []);

  const cancel = useCallback(() => {
    settlePendingDiscard();
    const current = phaseRef.current;
    const recorder = recorderRef.current;
    if ((current === "recording" || current === "paused") && recorder) {
      // Keep the recorder paused instead of stopping it, so Undo can bring the recording back.
      if (recorder.state === "recording") recorder.pause();
      setSegment(false);
      enterPhase("idle");
      const finalize = () => {
        discardedRef.current.add(recorder);
        if (recorderRef.current === recorder) {
          releaseMicrophone();
          partQueue().reset();
          resetDictationClock();
        }
        if (recorder.state !== "inactive") recorder.stop();
      };
      const restore = () => {
        if (recorder.state === "inactive") return false;
        enterPhase("paused");
        return true;
      };
      openDiscard({ recorder, restore, finalize });
      return;
    }
    if (current === "transcribing" || current === "failed") {
      // The audio stays in the queue during the Undo window; a result that lands meanwhile waits.
      const held: { result: VoicePartQueueResult | null } = { result: null };
      heldRef.current = held;
      enterPhase("idle");
      openDiscard({
        recorder: null,
        restore: () => {
          heldRef.current = null;
          if (held.result !== null) finishRef.current(held.result);
          else enterPhase(current);
          return true;
        },
        finalize: () => {
          if (heldRef.current === held) heldRef.current = null;
          partQueue().reset();
          resetDictationClock();
        },
      });
      return;
    }
    cancelledRef.current = true;
    partQueue().reset();
    releaseMicrophone();
    resetDictationClock();
    // A pending microphone request is let go: its late answer sees a newer attempt number.
    attemptRef.current += 1;
    enterPhase("idle");
  }, [
    enterPhase,
    openDiscard,
    partQueue,
    releaseMicrophone,
    resetDictationClock,
    setSegment,
    settlePendingDiscard,
  ]);

  const undoCancel = useCallback(() => phaseRef.current === "idle" && undo(), [undo]);

  const retry = useCallback(() => {
    if (phaseRef.current !== "failed") return;
    setFailedParts(0);
    enterPhase("transcribing");
    partQueue().retry();
  }, [enterPhase, partQueue]);

  const keepTranscribed = useCallback(() => {
    if (phaseRef.current !== "failed") return;
    const text = partQueue().text();
    const parts = partQueue().parts();
    partQueue().reset();
    enterPhase("idle");
    resetDictationClock();
    if (text !== "") callbacksRef.current.onText(text, parts);
  }, [enterPhase, partQueue, resetDictationClock]);

  // Leaving the session mid-recording must free the microphone and drop the request.
  useEffect(
    () => () => {
      cancelledRef.current = true;
      queueRef.current?.reset();
      if (levelTimerRef.current !== null) window.clearInterval(levelTimerRef.current);
      probeRef.current?.close();
      const recorder = recorderRef.current;
      if (recorder && recorder.state !== "inactive") recorder.stop();
      for (const track of streamRef.current?.getTracks() ?? []) track.stop();
    },
    []
  );

  return {
    phase,
    recordedMs,
    segmentStartedAt,
    atLimit,
    failedParts,
    stream,
    start,
    stop,
    pause,
    resume,
    cancel,
    undoCancel,
    retry,
    keepTranscribed,
    switchMicrophone: switchToMicrophone,
  };
}
