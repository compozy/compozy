import { MIN_RECORDING_MS } from "./voice-dictation-support";
import type { Part } from "./voice-dictation-types";

/**
 * Long dictation is cut into parts at natural pauses: each part is a standalone recording that
 * is transcribed while the operator keeps talking, so finishing only waits for the last one.
 * Parts stay under Whisper's 30 second window, which keeps every request about as fast as a
 * short clip.
 */

/** A part is cut at the first pause after this much recorded time. */
export const PART_TARGET_MS = 15_000;

/** A part is cut here even without a pause, before it spills into a second Whisper window. */
export const PART_MAX_MS = 28_000;

/** How long the level must stay quiet to count as a pause between phrases. */
export const PAUSE_CUT_MS = 400;

/**
 * Room left below the upload ceiling when a part is cut for size. A chunk can land between the
 * check and the cut, and browsers that ignore the requested bitrate write larger chunks, so the
 * margin covers several seconds of audio rather than a single chunk.
 */
export function partBytesMargin(maxBytes: number): number {
  return Math.max(maxBytes * 0.05, 64 * 1024);
}

/** How often the microphone level is read to find pauses. */
export const LEVEL_SAMPLE_MS = 100;

/** Below this level the microphone counts as quiet (about -40 dBFS). */
const QUIET_LEVEL = 0.04;

/** A part that never reaches this level is not sent: Whisper invents text for silence. */
const SPEECH_LEVEL = 0.08;

/** Root-mean-square of a time-domain frame, scaled so normal speech fills most of the bar. */
export function frameLevel(frame: Uint8Array): number {
  let sum = 0;
  for (const sample of frame) {
    const centered = (sample - 128) / 128;
    sum += centered * centered;
  }
  return Math.min(1, Math.sqrt(sum / frame.length) * 4);
}

export interface LevelProbe {
  /** Current loudness, 0 to 1. */
  read: () => number;
  close: () => void;
}

/** Reads the microphone level in this browser; null where Web Audio is unavailable. */
export function openLevelProbe(stream: MediaStream): LevelProbe | null {
  if (typeof AudioContext === "undefined") return null;
  try {
    const context = new AudioContext();
    const source = context.createMediaStreamSource(stream);
    const analyser = context.createAnalyser();
    analyser.fftSize = 512;
    source.connect(analyser);
    const frame = new Uint8Array(analyser.fftSize);
    return {
      read: () => {
        analyser.getByteTimeDomainData(frame);
        return frameLevel(frame);
      },
      close: () => {
        source.disconnect();
        void context.close();
      },
    };
  } catch {
    return null;
  }
}

export function isQuiet(level: number): boolean {
  return level < QUIET_LEVEL;
}

export function isSpeech(level: number): boolean {
  return level >= SPEECH_LEVEL;
}

/** Whether a part recorded for `partMs` should be cut now. */
export function shouldCutPart(partMs: number, quietMs: number): boolean {
  if (partMs >= PART_MAX_MS) return true;
  return partMs >= PART_TARGET_MS && quietMs >= PAUSE_CUT_MS;
}

/** One part's text: the final transcript once it arrives, the latest interim text until then. */
export interface PartText {
  final: string | null;
  interim: string;
}

function joinTexts(parts: readonly PartText[], pick: (part: PartText) => string): string {
  let joined = "";
  for (const part of parts) {
    const text = pick(part);
    if (text === "") continue;
    joined = joined === "" ? text : `${joined} ${text}`;
  }
  return joined;
}

/** What the draft shows while recording: finished parts plus interim text for the rest. */
export function shownText(parts: readonly PartText[]): string {
  return joinTexts(parts, part => part.final ?? part.interim);
}

/** The dictation's result: final transcripts only, in recording order. */
export function finalText(parts: readonly PartText[]): string {
  return joinTexts(parts, part => part.final ?? "");
}

/** A fresh part on `recorder`, starting at `startedAtMs` of recorded time. */
export function newPart(recorder: MediaRecorder, startedAtMs: number, index: number): Part {
  return {
    recorder,
    chunks: [],
    bytes: 0,
    startedAtMs,
    index,
    voiced: false,
    // Stays false without Web Audio, so every part is sent when silence can't be measured.
    heard: false,
    cutNow: false,
    replaced: false,
    endedAtMs: 0,
  };
}

/** A part is skipped when it is empty, silent, or a sliver after a cut (the first never is). */
export function partWorthSending(part: Part, size: number, endedAtMs: number): boolean {
  const tooShort = endedAtMs - part.startedAtMs < MIN_RECORDING_MS && part.index > 0;
  const silent = part.heard && !part.voiced;
  return size > 0 && !tooShort && !silent;
}
