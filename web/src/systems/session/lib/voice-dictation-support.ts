import * as m from "@compozy/i18n/messages/composer_states";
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
  if (microphoneLost)
    return m.composer_states_the_microphone_disconnected_transcribing_what_was_recorded();
  if (part.captureFailed)
    return m.composer_states_recording_stopped_early_with_an_error_transcribing_what();
  return null;
}

export const FALLBACK_MICROPHONE_NOTICE =
  m.composer_states_the_chosen_microphone_is_not_available_recording_from();

export function microphoneErrorMessage(error: unknown): string {
  const name = error instanceof DOMException ? error.name : "";
  if (name === "NotAllowedError" || name === "SecurityError") {
    return m.composer_states_microphone_access_was_blocked_allow_it_for_this();
  }
  if (name === "NotFoundError" || name === "OverconstrainedError") {
    return m.composer_states_no_microphone_was_found();
  }
  if (name === "NotReadableError") {
    return m.composer_states_the_microphone_is_in_use_by_another_app();
  }
  return m.composer_states_couldnt_start_the_microphone();
}

export function transcriptionErrorMessage(error: unknown): string {
  if (error instanceof VoiceTranscriptionError) {
    if (error.statusCode === 503) {
      return m.composer_states_dictation_is_off_set_session_voice_endpoint_in();
    }
    if (error.statusCode === 413)
      return m.composer_states_the_recording_is_too_long_to_transcribe();
    if (error.statusCode === 504)
      return m.composer_states_the_speech_to_text_service_took_too_long();
    if (error.statusCode === 502) {
      return m.composer_states_the_speech_to_text_service_couldnt_transcribe_the();
    }
    return error.message;
  }
  return m.composer_states_couldnt_transcribe_the_recording();
}

/** Tells the operator that some parts failed and that their audio is kept for a retry. */
export function untranscribedMessage(failed: number, error: unknown): string {
  const parts =
    failed === 1 ? m.composer_states_1_part() : m.composer_states_failed_parts({ failed });
  return m.composer_states_parts_of_the_dictation_couldnt_be_transcribed_detail1({
    parts,
    detail1: transcriptionErrorMessage(error),
  });
}
