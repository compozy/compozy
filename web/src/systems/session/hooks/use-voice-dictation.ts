import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import {
  addChunk,
  samplePartLevel,
  LEVEL_SAMPLE_MS,
  newPart,
  type LevelProbe,
  openLevelProbe,
  shouldCutPart,
} from "../lib/voice-dictation-parts";
import {
  DISCARD_UNDO_MS,
  captureEndedNotice,
  getFallbackMicrophoneNotice,
  MAX_RECORDING_MS,
  MIN_RECORDING_MS,
  microphoneErrorMessage,
  startRecorder,
  untranscribedMessage,
  voiceRecordingSupported,
} from "../lib/voice-dictation-support";
import type {
  Part,
  VoiceDictation,
  VoiceDictationOptions,
  VoiceDictationPhase,
} from "../lib/voice-dictation-types";
import { discardForUndo, type HeldResult } from "../lib/voice-dictation-discard";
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
 * is transcribed while recording continues, so finishing waits for the last part only. Each part's
 * final text reaches the draft once, for review; no model runs here and nothing reaches the agent.
 */
export function useVoiceDictation({
  transcribe,
  maxBytes,
  onText,
  onProgress,
  onError,
  onWarning,
  onNotice,
  onUntranscribed,
}: VoiceDictationOptions): VoiceDictation {
  const locale = useLocale();

  const [phase, setPhase] = useState<VoiceDictationPhase>("idle");
  const { recordedMs, segmentStartedAt, recordedMsRef, setSegment, resetClock, elapsedNow } =
    useDictationClock();
  const [atLimit, setAtLimit] = useState(false);
  const [failedParts, setFailedParts] = useState(0);
  // Set while a finished dictation sits in the Undo window; its result waits here.
  const heldRef = useRef<HeldResult | null>(null);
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
  const finishingRef = useRef<MediaRecorder | null>(null); // Finish pressed, `stop` not delivered yet
  const {
    current: pendingDiscard,
    open: openDiscard,
    pending: discardPending,
    forget: forgetDiscard,
    settle: settlePendingDiscard,
    undo,
  } = usePendingDiscard();
  // A discarded recorder may still fire `stop` after a new dictation began; it must not touch it.
  const discardedRef = useRef(new WeakSet<MediaRecorder>());
  const callbacks = { onText, onProgress, onError, onWarning, onNotice, onUntranscribed };
  const callbacksRef = useRef(callbacks);
  // The recorder callbacks outlive the render that created them; read the newest handlers.
  useLayoutEffect(() => {
    callbacksRef.current = callbacks;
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
    finishingRef.current = null;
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
        callbacksRef.current.onUntranscribed?.(untranscribedMessage(failed, error, getLocale()));
        return;
      }
      enterPhase("idle");
      resetDictationClock();
      if (text !== "") callbacksRef.current.onText(text, parts);
      else
        callbacksRef.current.onError(
          m.session_actions_no_speech_was_recognized({}, { locale: getLocale() })
        );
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

  /**
   * Starts recording a new part on the open microphone. The part becomes the current one only once
   * its recorder started: when it cannot start, this throws and the previous part keeps recording.
   */
  const beginPart = useCallback(
    (media: MediaStream) => {
      // Its events arrive on a later task, after the handlers below are in place.
      const { recorder, type } = startRecorder(media);
      const part = newPart(recorder, elapsedNow(), partQueue().open(), partQueue().token());
      recorder.ondataavailable = event => {
        const live = recorder.state === "recording";
        if (addChunk(part, event.data, live, maxBytes)) checkCutRef.current();
      };
      recorder.onerror = () => (part.captureFailed = true);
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
        // Discarded after Finish: the audio waits for Undo, out of sight, like a finished dictation.
        const held = heldRef.current;
        if (recordedMsRef.current < MIN_RECORDING_MS) {
          partQueue().reset();
          if (held !== null) {
            held.result = { text: "", parts: [], error: null, failed: 0 };
            return;
          }
          callbacksRef.current.onError(m.session_actions_nothing_was_recorded({}, { locale }));
          enterPhase("idle");
          resetDictationClock();
          return;
        }
        const ended = captureEndedNotice(microphoneLostRef.current, part, locale);
        if (ended !== null) callbacksRef.current.onNotice?.(ended);
        if (held === null) enterPhase("transcribing");
        partQueue().addPart(part, recording, recordedMsRef.current);
        partQueue().finish();
      };
      partRef.current = part;
      recorderRef.current = recorder;
      return part;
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
      locale,
    ]
  );

  /**
   * The new part starts before the old one stops. When it cannot start, the old one keeps going and
   * the next attempt waits a full part length (or the next chunk near the size ceiling).
   */
  const cutPart = useCallback(
    (part: Part, media: MediaStream) => {
      // After Finish the recorder is stopping: a new part would outlive it and record on.
      if (finishingRef.current !== null) return false;
      const startedInPause = quietSinceRef.current !== null;
      quietSinceRef.current = null;
      const endedAtMs = elapsedNow();
      try {
        beginPart(media).startedInPause = startedInPause;
      } catch {
        part.cutNow = false;
        part.cutTriedAtMs = endedAtMs;
        return false;
      }
      part.replaced = true;
      part.endedAtMs = endedAtMs;
      part.recorder.stop();
      return true;
    },
    [beginPart, elapsedNow]
  );

  /** Watches the microphone level and cuts the part at the first pause once it is long enough. */
  const watchLevel = useCallback(() => {
    const part = partRef.current;
    const media = streamRef.current;
    const live = phaseRef.current === "recording" && finishingRef.current === null;
    if (part === null || media === null || !live) {
      quietSinceRef.current = null;
      return;
    }
    const now = performance.now();
    const level = probeRef.current?.read();
    quietSinceRef.current = samplePartLevel(part, level, quietSinceRef.current, now);
    const quietMs = quietSinceRef.current === null ? 0 : now - quietSinceRef.current;
    const atMax = elapsedNow() >= MAX_RECORDING_MS;
    if (!atMax && !part.cutNow && !shouldCutPart(elapsedNow() - part.cutTriedAtMs, quietMs)) return;
    cutPart(part, media);
    if (!atMax) return;
    // At the limit what was said is transcribed now; the dictation waits paused, never finished.
    recorderRef.current?.pause();
    setSegment(false);
    setAtLimit(true);
    enterPhase("paused");
    callbacksRef.current.onNotice?.(
      m.session_actions_dictation_paused_at_the_minutes_minute_limit_everything(
        {
          minutes: MAX_RECORDING_MS / 60_000,
        },
        { locale }
      )
    );
  }, [cutPart, elapsedNow, enterPhase, setSegment, locale]);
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
      callbacksRef.current.onError(
        m.session_actions_dictation_needs_a_secure_connection_https_or_localhost({}, { locale })
      );
      return;
    }
    releaseMicrophone(); // A discarded recorder may not have delivered `stop` yet.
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
          callbacksRef.current.onNotice?.(getFallbackMicrophoneNotice());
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
        callbacksRef.current.onError(microphoneErrorMessage(error, locale));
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
    locale,
  ]);

  const switchRequestRef = useRef(0);
  const switchToMicrophone = useCallback(
    (id: string) =>
      switchMicrophone(id, {
        part: partRef,
        stream: streamRef,
        phase: phaseRef,
        probe: probeRef,
        recorder: recorderRef,
        request: switchRequestRef,
        attempt: attemptRef,
        cancelled: cancelledRef,
        finishing: finishingRef,
        showStream: setStream,
        watchTracks,
        cutPart,
        onWarning: message => callbacksRef.current.onWarning?.(message),
        onNotice: message => callbacksRef.current.onNotice?.(message),
      }),
    [cutPart, watchTracks]
  );

  const stop = useCallback(() => {
    const recorder = recorderRef.current;
    if (!recorder || recorder.state === "inactive") return;
    finishingRef.current = recorder;
    recorder.stop();
  }, []);

  const cancel = useCallback(
    (onUndoEnd?: () => void): number | null => {
      settlePendingDiscard();
      const id = discardForUndo(
        {
          phase: phaseRef,
          recorder: recorderRef,
          finishing: finishingRef,
          held: heldRef,
          discarded: discardedRef,
          finish: finishRef,
          enterPhase,
          setSegment,
          releaseMicrophone,
          reset: () => {
            partQueue().reset();
            resetDictationClock();
          },
          open: openDiscard,
        },
        onUndoEnd
      );
      if (id !== undefined) return id;
      cancelledRef.current = true;
      partQueue().reset();
      releaseMicrophone();
      resetDictationClock();
      // A pending microphone request is let go: its late answer sees a newer attempt number.
      attemptRef.current += 1;
      enterPhase("idle");
      return null;
    },
    [
      enterPhase,
      openDiscard,
      partQueue,
      releaseMicrophone,
      resetDictationClock,
      setSegment,
      settlePendingDiscard,
    ]
  );

  const undoCancel = useCallback((id: number) => phaseRef.current === "idle" && undo(id), [undo]);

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
    currentPhase: useCallback(() => phaseRef.current, []),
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
    canUndoCancel: discardPending,
    undoCancel,
    retry,
    keepTranscribed,
    switchMicrophone: switchToMicrophone,
  };
}
