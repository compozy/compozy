import { VoiceTranscriptionError } from "../adapters/session-voice-api";
import type { Part } from "./voice-dictation-types";

/** Opus first: it is small and every speech-to-text endpoint accepts it; Safari records AAC. */
const PREFERRED_RECORDING_TYPES = ["audio/webm;codecs=opus", "audio/ogg;codecs=opus", "audio/mp4"];

/** Speech needs little bandwidth; 32 kbit/s keeps a 25 MB ceiling above 100 minutes. */
export const RECORDING_BITS_PER_SECOND = 32_000;

export const CHUNK_MS = 1_000;

/** Recording pauses on its own at this length; the operator can still finish or discard it. */
export const MAX_RECORDING_MS = 1_800_000;

/** Shorter recordings are dropped without a request: Whisper invents text for near silence. */
export const MIN_RECORDING_MS = 1_000;

/** How long a discarded recording can be brought back with Undo. */
export const DISCARD_UNDO_MS = 8_000;

export function supportedRecordingType(): string | undefined {
  if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
    return undefined;
  }
  return PREFERRED_RECORDING_TYPES.find(type => MediaRecorder.isTypeSupported(type));
}

/** Whether this browser can record at all: a secure context with a microphone API. */
/** A recorder on `media`, already started, in the best supported format; throws if it cannot start. */
export function startRecorder(media: MediaStream): { recorder: MediaRecorder; type: string } {
  const mimeType = supportedRecordingType();
  const recorder = new MediaRecorder(media, {
    ...(mimeType ? { mimeType } : {}),
    audioBitsPerSecond: RECORDING_BITS_PER_SECOND,
  });
  recorder.start(CHUNK_MS);
  return { recorder, type: recorder.mimeType || mimeType || "audio/webm" };
}

export function voiceRecordingSupported(): boolean {
  return (
    typeof navigator !== "undefined" &&
    typeof navigator.mediaDevices?.getUserMedia === "function" &&
    typeof MediaRecorder !== "undefined"
  );
}

/** Why capture ended before the operator finished, or null when it did not. */
export function captureEndedNotice(microphoneLost: boolean, part: Part): string | null {
  if (microphoneLost) return "The microphone disconnected. Transcribing what was recorded.";
  if (part.captureFailed)
    return "Recording stopped early with an error. Transcribing what was recorded.";
  return null;
}

export const FALLBACK_MICROPHONE_NOTICE =
  "The chosen microphone is not available. Recording from the system default.";

export function microphoneErrorMessage(error: unknown): string {
  const name = error instanceof DOMException ? error.name : "";
  if (name === "NotAllowedError" || name === "SecurityError") {
    return "Microphone access was blocked. Allow it for this app and try again.";
  }
  if (name === "NotFoundError" || name === "OverconstrainedError") {
    return "No microphone was found.";
  }
  if (name === "NotReadableError") {
    return "The microphone is in use by another app.";
  }
  return "Couldn't start the microphone.";
}

export function transcriptionErrorMessage(error: unknown): string {
  if (error instanceof VoiceTranscriptionError) {
    if (error.statusCode === 503) {
      return "Dictation is off. Set session.voice.endpoint in the daemon config.";
    }
    if (error.statusCode === 413) return "The recording is too long to transcribe.";
    if (error.statusCode === 504) return "The speech-to-text service took too long to answer.";
    if (error.statusCode === 502) {
      return "The speech-to-text service couldn't transcribe the recording. Check that it is running.";
    }
    return error.message;
  }
  return "Couldn't transcribe the recording.";
}

/** Tells the operator that some parts failed and that their audio is kept for a retry. */
export function untranscribedMessage(failed: number, error: unknown): string {
  const parts = failed === 1 ? "1 part" : `${failed} parts`;
  return `${parts} of the dictation couldn't be transcribed. ${transcriptionErrorMessage(error)} The audio is kept: retry, or keep the text transcribed so far.`;
}
