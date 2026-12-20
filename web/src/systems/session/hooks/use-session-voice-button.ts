import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useAui } from "@assistant-ui/react";
import { type RefObject, useCallback, useEffect, useRef } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { dismissNotice, notifyUser } from "@/lib/user-feedback";
import { unshownText } from "../lib/voice-dictation-parts";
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
  /** The operator's text: the draft at the start or as last edited. Dictated text goes after it. */
  base: string;
  /** The parts `base` already holds, from before an edit, so they are not appended again. */
  baseParts: readonly string[];
  /** What this dictation last wrote after `base`, or null when it wrote nothing since. */
  written: string | null;
  /** Each part's text as last shown in the draft. */
  shownParts: readonly string[];
}

function newDraft(base: string): DictationDraft {
  return { base, baseParts: [], written: null, shownParts: [] };
}

/**
 * Wires dictation to the composer: the control exists when the daemon has a speech-to-text
 * endpoint or this browser can run the on-device model, each finished part's text joins the draft while recording, the final transcript
 * completes it, and Esc discards the recording along with that text (Undo brings both back).
 * Once the operator edits the draft mid-recording, dictation leaves that text alone and appends
 * only the parts it does not show yet. While recording, Enter finishes instead of sending and P pauses.
 */
export function useSessionVoiceButton(): SessionVoiceButtonState {
  const locale = useLocale();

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
  const ownsDraft = useCallback(
    (draft: DictationDraft) => readDraft() === (draft.written ?? draft.base),
    [readDraft]
  );
  /** Shows every part in the draft: after the operator's text, without repeating what it holds. */
  const showParts = useCallback(
    (draft: DictationDraft, parts: readonly string[]) => {
      if (!ownsDraft(draft)) {
        draft.base = readDraft();
        draft.baseParts = draft.shownParts;
        draft.written = null;
      }
      draft.shownParts = parts;
      const text = unshownText(parts, draft.baseParts);
      if (text === "") return;
      draft.written = appendToDraft(draft.base, text);
      aui.composer.setText(draft.written);
    },
    [aui, ownsDraft, readDraft]
  );

  // A dictation keeps the engine it started on: an endpoint configured meanwhile must not receive
  // audio that was recorded to stay on this device.
  const transcribeRef = useRef(engine.transcribe);
  const dictation = useVoiceDictation({
    transcribe: useCallback(
      (recording: Blob, signal: AbortSignal) => transcribeRef.current(recording, signal),
      []
    ),
    maxBytes: engine.maxBytes,
    onProgress: (_text, parts) => {
      if (draftRef.current !== null) showParts(draftRef.current, parts);
    },
    onText: (_text, parts) => {
      showParts(draftRef.current ?? newDraft(readDraft()), parts);
      draftRef.current = null;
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
    currentPhase,
    cancel: cancelDictation,
    start: startDictation,
    stop,
    pause,
    resume: resumeDictation,
    canUndoCancel,
    undoCancel,
    retry,
    switchMicrophone,
  } = dictation;
  const microphones = useMicrophones(phase === "recording" || phase === "paused", switchMicrophone);

  const { kind: engineKind, ready: engineReady, offer: offerModel, preload, transcribe } = engine;
  /**
   * Loads the model for the dictation that owns `draft`. When it cannot load, recording speech
   * nothing can transcribe stops, keeping what was said; a later dictation is left alone.
   */
  const preloadFor = useCallback(
    (draft: DictationDraft | null) =>
      preload(() => {
        if (draft === null || draftRef.current !== draft) return false;
        // Read live: the microphone may have opened before its phase is rendered.
        if (currentPhase() === "requesting") {
          draftRef.current = null;
          cancelDictation();
        } else {
          pause();
        }
        return true;
      }),
    [cancelDictation, currentPhase, pause, preload]
  );
  const onDeviceRef = useRef(false);
  const resume = useCallback(() => {
    if (onDeviceRef.current) preloadFor(draftRef.current);
    resumeDictation();
  }, [preloadFor, resumeDictation]);
  const start = useCallback(() => {
    // The model loaded after a failure that paused this dictation: go on where it stopped.
    if (currentPhase() === "paused") {
      resume();
      return;
    }
    if (currentPhase() !== "idle") return;
    // The on-device model is downloaded only after the operator agrees to it.
    if (engineKind === "local" && !engineReady) {
      offerModel();
      return;
    }
    onDeviceRef.current = engineKind === "local";
    transcribeRef.current = transcribe;
    draftRef.current = newDraft(readDraft());
    // Loading starts with the recording, so the first part rarely waits for it.
    if (onDeviceRef.current) preloadFor(draftRef.current);
    startDictation();
  }, [
    currentPhase,
    engineKind,
    engineReady,
    offerModel,
    preloadFor,
    readDraft,
    resume,
    startDictation,
    transcribe,
  ]);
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
    const owned = draft !== null && draft.written !== null && ownsDraft(draft);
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
      message: m.session_actions_dictation_discarded({}, { locale }),
      tone: "info",
      durationMs: DISCARD_UNDO_MS,
      action: {
        label: m.session_actions_undo({}, { locale }),
        onClick: () => {
          // An Undo for an older discard leaves a newer dictation and its draft alone.
          if (!canUndoCancel(id)) return;
          // The draft comes back before the dictation does: a transcript that finished during the
          // discard window is delivered by `undoCancel` and must see the draft it belongs to.
          const before = readDraft();
          if (owned && before === draft.base) {
            aui.composer.setText(shown);
          } else if (owned) {
            // The draft was edited since: the text the discard removed goes after the edit.
            const removed = draft.shownParts;
            Object.assign(draft, { base: before, written: null, shownParts: draft.baseParts });
            showParts(draft, removed);
          }
          draftRef.current = draft;
          if (undoCancel(id)) return;
          draftRef.current = null;
          aui.composer.setText(before);
        },
      },
    });
  }, [aui, cancelDictation, canUndoCancel, ownsDraft, readDraft, showParts, undoCancel, locale]);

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
    resume,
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
