import type { PendingDiscard, VoiceDictationPhase } from "./voice-dictation-types";
import type { VoicePartQueueResult } from "./voice-part-queue";

interface Ref<T> {
  current: T;
}

/** A finished dictation's result, kept out of the draft while its discard can still be undone. */
export interface HeldResult {
  result: VoicePartQueueResult | null;
}

/** The dictation state a discard reads and changes; owned by the dictation hook. */
export interface DiscardTarget {
  phase: Ref<VoiceDictationPhase>;
  recorder: Ref<MediaRecorder | null>;
  /** The recorder Finish stopped, until it delivers `stop`. */
  finishing: Ref<MediaRecorder | null>;
  held: Ref<HeldResult | null>;
  discarded: Ref<WeakSet<MediaRecorder>>;
  finish: Ref<(result: VoicePartQueueResult) => void>;
  enterPhase: (phase: VoiceDictationPhase) => void;
  setSegment: (running: boolean) => void;
  releaseMicrophone: () => void;
  /** Drops the queued parts and the recorded time. */
  reset: () => void;
  open: (discard: Omit<PendingDiscard, "timer" | "id">) => number;
}

/**
 * Discards a dictation that already holds speech and opens its Undo window, returning the
 * discard's id; undefined when nothing was recorded yet, so there is nothing to keep.
 */
export function discardForUndo(target: DiscardTarget, onEnd?: () => void): number | undefined {
  const current = target.phase.current;
  const recorder = target.recorder.current;
  const finishing = recorder !== null && target.finishing.current === recorder;
  if ((current === "recording" || current === "paused") && recorder && !finishing) {
    // Keep the recorder paused instead of stopping it, so Undo can bring the recording back.
    if (recorder.state === "recording") recorder.pause();
    target.setSegment(false);
    target.enterPhase("idle");
    const finalize = () => {
      target.discarded.current.add(recorder);
      if (target.recorder.current === recorder) {
        target.releaseMicrophone();
        target.reset();
      }
      if (recorder.state !== "inactive") recorder.stop();
    };
    const restore = () => {
      if (recorder.state === "inactive") return false;
      target.enterPhase("paused");
      return true;
    };
    return target.open({ recorder, restore, finalize, onEnd });
  }
  if (current !== "transcribing" && current !== "failed" && !finishing) return undefined;
  // The audio stays in the queue during the Undo window; a result that lands meanwhile waits. A
  // discard right after Finish lands here too, before its recorder delivered the last part.
  const held: HeldResult = { result: null };
  target.held.current = held;
  target.enterPhase("idle");
  const back = finishing ? "transcribing" : current;
  return target.open({
    recorder: null,
    restore: () => {
      target.held.current = null;
      if (held.result !== null) target.finish.current(held.result);
      else target.enterPhase(back);
      return true;
    },
    finalize: () => {
      if (target.held.current === held) target.held.current = null;
      // A recorder still stopping must not transcribe what was discarded for good.
      if (finishing) target.discarded.current.add(recorder);
      target.reset();
    },
    onEnd,
  });
}
