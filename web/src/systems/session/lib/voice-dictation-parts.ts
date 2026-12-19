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

/**
 * A part that never rises above this level (about -46 dBFS, under a quiet room) is not sent,
 * since Whisper invents text for silence. It is low on purpose: a quiet microphone must not drop speech.
 */
const SOUND_LEVEL = 0.02;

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

export function isSound(level: number): boolean {
  return level >= SOUND_LEVEL;
}

/** A hidden tab samples too rarely to classify a part as silent. */
export function samplePartLevel(
  part: Part,
  level: number | undefined,
  quietSince: number | null,
  now: number
): number | null {
  if (level === undefined) return quietSince;
  if (level > 0) part.heard = true;
  if (isSound(level) || document.hidden) part.voiced = true;
  return isQuiet(level) ? (quietSince ?? now) : null;
}

/** Whether a part recorded for `partMs` should be cut now. */
export function shouldCutPart(partMs: number, quietMs: number): boolean {
  if (partMs >= PART_MAX_MS) return true;
  return partMs >= PART_TARGET_MS && quietMs >= PAUSE_CUT_MS;
}

/** One part's text: null until its final transcript arrives. */
export interface PartText {
  final: string | null;
}

/** The final transcripts that arrived so far, in recording order. */
export function finalText(parts: readonly PartText[]): string {
  let joined = "";
  for (const part of parts) {
    const text = part.final ?? "";
    if (text === "") continue;
    joined = joined === "" ? text : `${joined} ${text}`;
  }
  return joined;
}

/** Final text of each part in recording order; "" for a part with no text yet. */
export function partTexts(parts: readonly PartText[]): string[] {
  return parts.map(part => part.final ?? "");
}

/**
 * Text of the parts that `shown` did not have yet, in recording order. A part that failed and
 * was recovered later can sit before parts already in the draft, so a prefix check is not enough.
 */
export function unshownText(parts: readonly string[], shown: readonly string[]): string {
  return finalText(
    parts.map((text, index) => ({ final: (shown[index] ?? "") === "" ? text : "" }))
  );
}

/** A fresh part on `recorder`, starting at `startedAtMs` of recorded time. */
export function newPart(
  recorder: MediaRecorder,
  startedAtMs: number,
  index: number,
  token: number
): Part {
  return {
    recorder,
    token,
    chunks: [],
    bytes: 0,
    startedAtMs,
    index,
    voiced: false,
    // Stays false without Web Audio, so every part is sent when silence can't be measured.
    heard: false,
    cutNow: false,
    cutTriedAtMs: startedAtMs,
    startedInPause: false,
    captureFailed: false,
    replaced: false,
    endedAtMs: 0,
  };
}

/** Keeps a recorded chunk; true when the cut rules should run now, as for a live part. */
export function addChunk(part: Part, data: Blob, live: boolean, maxBytes: number): boolean {
  if (data.size > 0) {
    part.chunks.push(data);
    part.bytes += data.size;
  }
  if (part.replaced || !live) return false;
  // Cut before the daemon's ceiling rather than lose the part to a 413.
  if (maxBytes > 0 && part.bytes >= maxBytes - partBytesMargin(maxBytes)) part.cutNow = true;
  return true;
}

/** A last part shorter than this holds no whole word unless it carries on speech cut mid-way. */
export const MIN_TAIL_MS = 500;

/**
 * A part is skipped when it is empty, measurably silent, or a short last part that cannot hold a
 * word: one begun at a pause, or one with no measured speech, such as the empty tail the time limit
 * leaves. Whisper turns such a tail (a click, a breath) into "Thank you.". A short tail with speech
 * after a forced cut can finish a word, so it is sent, as is a part cut while recording went on (a
 * microphone switch can cut one early).
 */
export function partWorthSending(part: Part, size: number, endedAtMs: number): boolean {
  const silent = part.heard && !part.voiced;
  const tail = part.index > 0 && !part.replaced && (part.startedInPause || !part.voiced);
  const crumb = tail && endedAtMs - part.startedAtMs < MIN_TAIL_MS;
  return size > 0 && !silent && !crumb;
}
