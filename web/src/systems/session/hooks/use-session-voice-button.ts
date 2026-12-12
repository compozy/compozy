import { useAui } from "@assistant-ui/react";
import { type RefObject, useCallback, useEffect, useRef } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { dismissNotice, notifyUser } from "@/lib/user-feedback";
import { unshownText } from "../lib/voice-dictation-parts";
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

export interface SessionVoiceButtonState extends Omit<VoiceDictation, "cancel"> {
  /** Discards the dictation, offering Undo while it can still be brought back. */
  cancel: () => void;
  enabled: boolean;
  elapsedMs: number;
  /** Recent microphone loudness, 0 to 1, oldest first. */
  levels: readonly number[];
  /** The system's name for the microphone being recorded; empty when unknown or idle. */
  microphone: string;
  microphones: Microphones;
  /** How speech becomes text, and the setup dialog of the on-device model. */
  engine: VoiceEngine;
  /** Attach to an element inside this composer, so its shortcuts ignore other composers. */
  anchorRef: RefObject<HTMLElement | null>;
}

/** A focused button, link or menu trigger keeps Enter for itself, inside the composer too. */
function isControlTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return (
    target.closest(
      'button, a[href], select, [role="button"], [role="menuitem"], [aria-haspopup]'
    ) !== null
  );
}

/** Typing targets keep plain letters; shortcuts without a modifier only apply outside them. */
function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || ["INPUT", "SELECT", "TEXTAREA"].includes(target.tagName);
}

const COMPOSER_SELECTOR = '[data-slot="session-composer"]';

/**
 * Dictation keys belong to this composer and the page, not to another session's composer, nor to
 * another field, dialog or menu. `anchor` sits inside the composer that owns the dictation.
 */
function ownsShortcut(target: EventTarget | null, anchor: HTMLElement | null): boolean {
  if (!(target instanceof HTMLElement)) return true;
  const composer = target.closest(COMPOSER_SELECTOR);
  if (composer !== null) return composer === anchor?.closest(COMPOSER_SELECTOR);
  if (target.closest('[role="dialog"], [role="alertdialog"], [role="menu"]') !== null) return false;
  return !isTypingTarget(target);
}

interface DictationDraft {
  /** The draft when recording started; dictated text is appended after it. */
  base: string;
  /** What this dictation last wrote, or null before its first finished part. */
  written: string | null;
  /** Each part's text as last shown in the draft, so an edited draft does not get it twice. */
  shownParts: readonly string[];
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
    onProgress: (text, parts) => {
      const draft = draftRef.current;
      if (draft === null || !ownsDraft()) return;
      draft.written = appendToDraft(draft.base, text);
      draft.shownParts = parts;
      aui.composer.setText(draft.written);
    },
    onText: (text, parts) => {
      const draft = draftRef.current;
      const owned = ownsDraft();
      draftRef.current = null;
      if (draft !== null && owned) {
        aui.composer.setText(appendToDraft(draft.base, text));
        return;
      }
      // The operator edited the draft: add only the parts it does not show yet.
      const rest = unshownText(parts, draft?.shownParts ?? []);
      if (rest !== "") aui.composer.setText(appendToDraft(readDraft(), rest));
    },
    onError: message => {
      draftRef.current = null;
      notifyUser({ message, tone: "error" });
    },
    // The dictation goes on, so the draft keeps its record of what it already shows.
    onWarning: message => notifyUser({ message, tone: "error" }),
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
    canUndoCancel,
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
    draftRef.current = { base: readDraft(), written: null, shownParts: [] };
    startDictation();
  }, [engineKind, engineReady, offerModel, readDraft, startDictation]);
  useEffect(() => {
    startRef.current = start;
  }, [start]);
  // A model that finishes loading after the composer is gone must not open the microphone.
  useEffect(
    () => () => {
      startRef.current = () => undefined;
    },
    []
  );

  const cancel = useCallback(() => {
    const draft = draftRef.current;
    const shown = readDraft();
    const owned = draft !== null && draft.written !== null && ownsDraft();
    if (owned) aui.composer.setText(draft.base);
    draftRef.current = null;
    // Everything after the microphone opened holds speech, so every such discard can be undone.
    let notice: string | number | null = null;
    let ended = false;
    // The Undo button goes away with the discard, not on the toast's own clock.
    const id = cancelDictation(() => {
      ended = true;
      if (notice !== null) dismissNotice(notice);
    });
    if (id === null || ended) return;
    notice = notifyUser({
      message: "Dictation discarded",
      tone: "info",
      durationMs: DISCARD_UNDO_MS,
      action: {
        label: "Undo",
        onClick: () => {
          // An Undo for an older discard leaves a newer dictation and its draft alone.
          if (!canUndoCancel(id)) return;
          // The draft comes back before the dictation does: a transcript that finished during the
          // discard window is delivered by `undoCancel` and must see the draft it belongs to.
          // Put the dictated text back only if nobody touched the draft since the discard.
          const restoreText = owned && readDraft() === draft.base;
          if (restoreText) aui.composer.setText(shown);
          draftRef.current = draft;
          if (undoCancel(id)) return;
          draftRef.current = null;
          if (restoreText) aui.composer.setText(draft.base);
        },
      },
    });
  }, [aui, cancelDictation, canUndoCancel, ownsDraft, readDraft, undoCancel]);

  const anchorRef = useRef<HTMLElement | null>(null);
  // An Enter the dictation used stays its own until released: when the transcript lands first, the
  // key's repeats must still not send the draft the operator has not read yet.
  const heldEnterRef = useRef(false);
  useEffect(() => {
    const onRepeat = (event: KeyboardEvent) => {
      if (event.key !== "Enter" || !event.repeat || !heldEnterRef.current) return;
      event.preventDefault();
      event.stopImmediatePropagation();
    };
    const onRelease = (event: KeyboardEvent) => {
      if (event.key === "Enter") heldEnterRef.current = false;
    };
    const onBlur = () => (heldEnterRef.current = false);
    window.addEventListener("keydown", onRepeat, true);
    window.addEventListener("keyup", onRelease, true);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onRepeat, true);
      window.removeEventListener("keyup", onRelease, true);
      window.removeEventListener("blur", onBlur);
    };
  }, []);
  useEffect(() => {
    if (phase === "idle") return;
    const capturing = phase === "recording" || phase === "paused";
    // Capture listeners on window: stopping immediate propagation also keeps a second open
    // dictation from acting on the same page-wide key.
    const onKeyDown = (event: KeyboardEvent) => {
      const plain = !event.altKey && !event.ctrlKey && !event.metaKey;
      if (!ownsShortcut(event.target, anchorRef.current)) return;
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopImmediatePropagation();
        cancel();
        return;
      }
      if (!plain || event.isComposing) return;
      const enter = event.key === "Enter" && !event.shiftKey;
      if (enter && isControlTarget(event.target)) return;
      if (enter && (capturing || phase === "failed")) heldEnterRef.current = true;
      if (enter && event.repeat) {
        // A held Enter finishes once; only a fresh press may send the draft afterwards.
        event.preventDefault();
        event.stopImmediatePropagation();
        return;
      }
      if (phase === "failed" && enter) {
        event.preventDefault();
        event.stopImmediatePropagation();
        retry();
        return;
      }
      if (!capturing) return;
      if (enter) {
        // Enter finishes the dictation; sending stays a separate, deliberate Enter afterwards.
        event.preventDefault();
        event.stopImmediatePropagation();
        stop();
        return;
      }
      if ((event.key === "p" || event.key === "P") && !isTypingTarget(event.target)) {
        event.preventDefault();
        event.stopImmediatePropagation();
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
    anchorRef,
  };
}
