import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { transcribeVoiceRecording } from "../adapters/session-voice-api";
import { interimRequester } from "../lib/voice-interim";
import {
  isQuiet,
  partBytesMargin,
  isSpeech,
  LEVEL_SAMPLE_MS,
  newPart,
  type LevelProbe,
  openLevelProbe,
  shouldCutPart,
} from "../lib/voice-dictation-parts";
import {
  CHUNK_MS,
  DISCARD_UNDO_MS,
  LIVE_PARTIAL_INTERVAL_MS,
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
import { VoicePartQueue, type VoicePartQueueResult } from "../lib/voice-part-queue";
import { useDictationClock } from "./use-dictation-clock";
import { usePendingDiscard } from "./use-pending-discard";

export type { VoiceDictation, VoiceDictationOptions, VoiceDictationPhase };

export {
  DISCARD_UNDO_MS,
  LIVE_PARTIAL_INTERVAL_MS,
  MAX_RECORDING_MS,
  MIN_RECORDING_MS,
  voiceRecordingSupported,
};

/**
 * Records dictation with MediaRecorder and sends it to the daemon, which forwards it to the
 * operator's speech-to-text endpoint. Long dictation is cut into parts at pauses and each part
 * is transcribed while recording continues, so finishing waits for the last part only. No
 * model runs here and nothing reaches the agent: the text lands in the composer for review.
 */
export function useVoiceDictation({
  computerId,
  maxBytes,
  live = false,
  onText,
  onPartial,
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
  const partialAbortRef = useRef<AbortController | null>(null);
  const recorderRef = useRef<MediaRecorder | null>(null);
  const partRef = useRef<Part | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const probeRef = useRef<LevelProbe | null>(null);
  const levelTimerRef = useRef<number | null>(null);
  const quietSinceRef = useRef<number | null>(null);
  const cancelledRef = useRef(false);
  // Each start gets a number; a microphone request that settles after a discard or a newer start
  // sees a different one and only releases what it opened.
  const attemptRef = useRef(0);
  const phaseRef = useRef<VoiceDictationPhase>("idle");
  const forcePartialRef = useRef(false);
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
  const callbacksRef = useRef({ onText, onPartial, onError, onNotice, onUntranscribed });
  // The recorder callbacks outlive the render that created them; read the newest handlers.
  useLayoutEffect(() => {
    callbacksRef.current = { onText, onPartial, onError, onNotice, onUntranscribed };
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
    partialAbortRef.current?.abort();
    partialAbortRef.current = null;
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

  const optionsRef = useRef({ computerId, live });
  const finishRef = useRef<(result: VoicePartQueueResult) => void>(() => undefined);
  const queueRef = useRef<VoicePartQueue | null>(null);
  /** The dictation's parts; created on first use and kept for the hook's lifetime. */
  const partQueue = useCallback(() => {
    queueRef.current ??= new VoicePartQueue({
      transcribe: (recording, signal) =>
        transcribeVoiceRecording(recording, signal, optionsRef.current.computerId),
      onProgress: shown => {
        // Text only reaches the draft while the operator is still recording this dictation.
        const capturing = phaseRef.current === "recording" || phaseRef.current === "paused";
        if (optionsRef.current.live && capturing && shown !== "") {
          callbacksRef.current.onPartial?.(shown);
        }
      },
      onDone: result => finishRef.current(result),
    });
    return queueRef.current;
  }, []);
  useLayoutEffect(() => {
    optionsRef.current = { computerId, live };
    finishRef.current = result => {
      const held = heldRef.current;
      if (held !== null) {
        held.result = result;
        return;
      }
      const { text, error, failed } = result;
      if (failed > 0) {
        // Nothing is finished while audio is still untranscribed: the operator decides.
        setFailedParts(failed);
        enterPhase("failed");
        callbacksRef.current.onUntranscribed?.(untranscribedMessage(failed, error));
        return;
      }
      enterPhase("idle");
      resetDictationClock();
      if (text !== "") callbacksRef.current.onText(text);
      else callbacksRef.current.onError("No speech was recognized.");
    };
  });

  const pause = useCallback(() => {
    const recorder = recorderRef.current;
    if (phaseRef.current !== "recording" || recorder?.state !== "recording") return;
    // One last interim result so the draft shows everything said before the pause.
    forcePartialRef.current = true;
    recorder.requestData();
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
      const part = newPart(recorder, elapsedNow(), partQueue().open());
      const type = recorder.mimeType || mimeType || "audio/webm";
      const requestPartial = interimRequester({
        part,
        type,
        queue: partQueue(),
        inFlight: partialAbortRef,
        computerId,
        blocked: () => !live || cancelledRef.current,
      });
      recorder.ondataavailable = event => {
        if (event.data.size > 0) {
          part.chunks.push(event.data);
          part.bytes += event.data.size;
        }
        if (part.replaced) return;
        if (forcePartialRef.current) {
          forcePartialRef.current = false;
          requestPartial(true);
          return;
        }
        if (recorder.state !== "recording") return;
        // Cut before the daemon's ceiling rather than lose the part to a 413.
        if (maxBytes > 0 && part.bytes >= maxBytes - partBytesMargin(maxBytes)) part.cutNow = true;
        requestPartial(false);
        checkCutRef.current();
      };
      recorder.onstop = () => {
        const recording = new Blob(part.chunks, { type });
        if (part.replaced) {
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
      computerId,
      elapsedNow,
      enterPhase,
      forgetDiscard,
      live,
      maxBytes,
      partQueue,
      pendingDiscard,
      recordedMsRef,
      releaseMicrophone,
      resetDictationClock,
      setSegment,
    ]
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
      if (isSpeech(level)) part.voiced = true;
      if (!isQuiet(level)) quietSinceRef.current = null;
      else quietSinceRef.current ??= now;
    }
    const quietMs = quietSinceRef.current === null ? 0 : now - quietSinceRef.current;
    const atMax = elapsedNow() >= MAX_RECORDING_MS;
    if (!atMax && !part.cutNow && !shouldCutPart(elapsedNow() - part.startedAtMs, quietMs)) return;
    // The new part starts before the old one stops, so the cut loses no audio.
    quietSinceRef.current = null;
    part.replaced = true;
    part.endedAtMs = elapsedNow();
    beginPart(media);
    part.recorder.stop();
    if (!atMax) return;
    // At the limit everything said so far goes to transcription now, and the dictation waits,
    // paused on an empty part, for the operator to finish or discard it.
    recorderRef.current?.pause();
    setSegment(false);
    setAtLimit(true);
    enterPhase("paused");
    callbacksRef.current.onNotice?.(
      `Dictation paused at the ${MAX_RECORDING_MS / 60_000} minute limit. Everything recorded is being transcribed; finish to add it to the draft.`
    );
  }, [beginPart, elapsedNow, enterPhase, setSegment]);
  useLayoutEffect(() => {
    checkCutRef.current = watchLevel;
  });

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
    void navigator.mediaDevices
      .getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } })
      .then(media => {
        if (stale()) {
          for (const track of media.getTracks()) track.stop();
          return;
        }
        // Held before the recorder exists, so a recorder that fails to start still frees the mic.
        streamRef.current = media;
        probeRef.current = openLevelProbe(media);
        beginPart(media);
        // A device unplugged or a revoked permission ends the track; the recorder then stops
        // by itself and what was already captured is transcribed instead of lost.
        for (const track of media.getTracks()) {
          track.onended = () => {
            microphoneLostRef.current = true;
            const recorder = recorderRef.current;
            if (recorder && recorder.state !== "inactive") recorder.stop();
          };
        }
        levelTimerRef.current = window.setInterval(watchLevel, LEVEL_SAMPLE_MS);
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
    watchLevel,
  ]);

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
      partialAbortRef.current?.abort();
      forcePartialRef.current = false;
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
    partQueue().reset();
    enterPhase("idle");
    resetDictationClock();
    if (text !== "") callbacksRef.current.onText(text);
  }, [enterPhase, partQueue, resetDictationClock]);

  // Leaving the session mid-recording must free the microphone and drop the request.
  useEffect(
    () => () => {
      cancelledRef.current = true;
      queueRef.current?.reset();
      partialAbortRef.current?.abort();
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
  };
}
