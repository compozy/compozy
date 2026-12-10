import { useAui } from "@assistant-ui/react";
import { useCallback, useEffect, useRef } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { notifyUser } from "@/lib/user-feedback";
import { prepareLocalEngine } from "../lib/voice-local-engine";
import { microphoneName } from "../lib/voice-microphone";
import { useAudioLevel } from "./use-audio-level";
import { type Microphones, useMicrophones } from "./use-microphones";
import { useRecordingElapsed } from "./use-recording-elapsed";
import { DISCARD_UNDO_MS, useVoiceDictation, type VoiceDictation } from "./use-voice-dictation";
import { useVoiceEngine, type VoiceEngine } from "./use-voice-engine";

/** Appends dictated text after the draft, separated by one space, and leaves it unsent. */
export function appendToDraft(current: string, dictated: string): string {
  if (current.trim() === "") return dictated;
  return /\s$/.test(current) ? `${current}${dictated}` : `${current} ${dictated}`;
}

export interface SessionVoiceButtonState extends VoiceDictation {
  enabled: boolean;
  elapsedMs: number;
  /** Recent microphone loudness, 0 to 1, oldest first. */
  levels: readonly number[];
  /** The system's name for the microphone being recorded; empty when unknown or idle. */
  microphone: string;
  microphones: Microphones;
  /** How speech becomes text, and the setup dialog of the on-device model. */
  engine: VoiceEngine;
}

/** Typing targets keep plain letters; shortcuts without a modifier only apply outside them. */
function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || ["INPUT", "SELECT", "TEXTAREA"].includes(target.tagName);
}

/** Dictation keys belong to the composer and the page, not to another field, dialog or menu. */
function ownsShortcut(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return true;
  if (target.closest('[data-slot="session-composer"]') !== null) return true;
  if (target.closest('[role="dialog"], [role="alertdialog"], [role="menu"]') !== null) return false;
  return !isTypingTarget(target);
}

interface DictationDraft {
  /** The draft when recording started; dictated text is appended after it. */
  base: string;
  /** What this dictation last wrote, or null before its first finished part. */
  written: string | null;
  /** The dictated text already in the draft, so an edited draft does not get it twice. */
  shown: string;
}

/**
 * Wires dictation to the composer: the control exists when the daemon has a speech-to-text
 * endpoint or this browser can run the on-device model, each finished part's text joins the draft while recording, the final transcript
 * completes it, and Esc discards the recording along with that text (Undo brings both back).
 * Once the operator edits the draft mid-recording, dictation stops rewriting it and appends only
 * the text it has not shown yet. While recording, Enter finishes instead of sending and P pauses.
 */
export function useSessionVoiceButton(): SessionVoiceButtonState {
  const aui = useAui();
  const computerId = useCurrentComputerId();
  const startRef = useRef<() => void>(() => undefined);
  const engine = useVoiceEngine(
    computerId,
    useCallback(() => startRef.current(), [])
  );
  const draftRef = useRef<DictationDraft | null>(null);

  const readDraft = useCallback(() => aui.composer.getState().text, [aui]);
  /** True while the composer still shows exactly what dictation wrote last. */
  const ownsDraft = useCallback(() => {
    const draft = draftRef.current;
    if (draft === null) return false;
    return readDraft() === (draft.written ?? draft.base);
  }, [readDraft]);

  const dictation = useVoiceDictation({
    transcribe: engine.transcribe,
    maxBytes: engine.maxBytes,
    onProgress: text => {
      const draft = draftRef.current;
      if (draft === null || !ownsDraft()) return;
      draft.written = appendToDraft(draft.base, text);
      draft.shown = text;
      aui.composer.setText(draft.written);
    },
    onText: text => {
      const draft = draftRef.current;
      const owned = ownsDraft();
      draftRef.current = null;
      if (draft !== null && owned) {
        aui.composer.setText(appendToDraft(draft.base, text));
        return;
      }
      const shown = draft?.shown ?? "";
      const rest = shown !== "" && text.startsWith(shown) ? text.slice(shown.length).trim() : text;
      if (rest !== "") aui.composer.setText(appendToDraft(readDraft(), rest));
    },
    onError: message => {
      draftRef.current = null;
      notifyUser({ message, tone: "error" });
    },
    onNotice: message => notifyUser({ message, tone: "info" }),
    // The dictation stays open with its audio, so the draft keeps its link to it.
    onUntranscribed: message => notifyUser({ message, tone: "error" }),
  });
  const elapsedMs = useRecordingElapsed(dictation.recordedMs, dictation.segmentStartedAt);
  const levels = useAudioLevel(dictation.stream);
  const {
    phase,
    cancel: cancelDictation,
    start: startDictation,
    stop,
    pause,
    resume,
    undoCancel,
    retry,
    switchMicrophone,
  } = dictation;
  const microphones = useMicrophones(phase === "recording" || phase === "paused", switchMicrophone);

  const { kind: engineKind, ready: engineReady, offer: offerModel } = engine;
  const start = useCallback(() => {
    // The on-device model is downloaded only after the operator agrees to it.
    if (engineKind === "local" && !engineReady) {
      offerModel();
      return;
    }
    // Loading starts with the recording, so the first part rarely waits for it.
    if (engineKind === "local") void prepareLocalEngine().catch(() => undefined);
    draftRef.current = { base: readDraft(), written: null, shown: "" };
    startDictation();
  }, [engineKind, engineReady, offerModel, readDraft, startDictation]);
  useEffect(() => {
    startRef.current = start;
  }, [start]);

  const cancel = useCallback(() => {
    const draft = draftRef.current;
    const shown = readDraft();
    const owned = draft !== null && draft.written !== null && ownsDraft();
    if (owned) aui.composer.setText(draft.base);
    draftRef.current = null;
    // Everything after the microphone opened holds speech, so every such discard can be undone.
    const undoable = phase !== "idle" && phase !== "requesting";
    cancelDictation();
    if (!undoable) return;
    notifyUser({
      message: "Dictation discarded",
      tone: "info",
      durationMs: DISCARD_UNDO_MS,
      action: {
        label: "Undo",
        onClick: () => {
          if (!undoCancel()) return;
          draftRef.current = draft;
          // Put the dictated text back only if nobody touched the draft since the discard.
          if (owned && readDraft() === draft.base) aui.composer.setText(shown);
        },
      },
    });
  }, [aui, cancelDictation, ownsDraft, phase, readDraft, undoCancel]);

  useEffect(() => {
    if (phase === "idle") return;
    const capturing = phase === "recording" || phase === "paused";
    const onKeyDown = (event: KeyboardEvent) => {
      const plain = !event.altKey && !event.ctrlKey && !event.metaKey;
      if (!ownsShortcut(event.target)) return;
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        cancel();
        return;
      }
      if (!plain || event.isComposing) return;
      if (phase === "failed" && event.key === "Enter" && !event.shiftKey) {
        event.preventDefault();
        event.stopPropagation();
        retry();
        return;
      }
      if (!capturing) return;
      if (event.key === "Enter" && !event.shiftKey) {
        // Enter finishes the dictation; sending stays a separate, deliberate Enter afterwards.
        event.preventDefault();
        event.stopPropagation();
        stop();
        return;
      }
      if ((event.key === "p" || event.key === "P") && !isTypingTarget(event.target)) {
        event.preventDefault();
        event.stopPropagation();
        if (phase === "recording") pause();
        else resume();
      }
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [phase, cancel, pause, resume, retry, stop]);

  return {
    ...dictation,
    start,
    cancel,
    enabled: engine.kind !== "none",
    elapsedMs,
    levels,
    microphone: microphoneName(dictation.stream),
    microphones,
    engine,
  };
}
