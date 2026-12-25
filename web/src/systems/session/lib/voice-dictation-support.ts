import { session_actions_dictation_paused_at_the_minutes_minute_limit_everything } from "@compozy/i18n/messages/session_actions";
import { type Locale } from "@compozy/i18n";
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
export function captureEndedNotice(
  microphoneLost: boolean,
  part: Part,
  locale: Locale
): string | null {
  if (microphoneLost)
    return m.composer_states_the_microphone_disconnected_transcribing_what_was_recorded(
      {},
      { locale }
    );
  if (part.captureFailed)
    return m.composer_states_recording_stopped_early_with_an_error_transcribing_what(
      {},
      { locale }
    );
  return null;
}

export const getFallbackMicrophoneNotice =
  m.composer_states_the_chosen_microphone_is_not_available_recording_from;

export function microphoneErrorMessage(error: unknown, locale: Locale): string {
  const name = error instanceof DOMException ? error.name : "";
  if (name === "NotAllowedError" || name === "SecurityError") {
    return m.composer_states_microphone_access_was_blocked_allow_it_for_this({}, { locale });
  }
  if (name === "NotFoundError" || name === "OverconstrainedError") {
    return m.composer_states_no_microphone_was_found({}, { locale });
  }
  if (name === "NotReadableError") {
    return m.composer_states_the_microphone_is_in_use_by_another_app({}, { locale });
  }
  return m.composer_states_couldnt_start_the_microphone({}, { locale });
}

export function transcriptionErrorMessage(error: unknown, locale: Locale): string {
  if (error instanceof VoiceTranscriptionError) {
    if (error.statusCode === 503) {
      return m.composer_states_dictation_is_off_set_session_voice_endpoint_in({}, { locale });
    }
    if (error.statusCode === 413)
      return m.composer_states_the_recording_is_too_long_to_transcribe({}, { locale });
    if (error.statusCode === 504)
      return m.composer_states_the_speech_to_text_service_took_too_long({}, { locale });
    if (error.statusCode === 502) {
      return m.composer_states_the_speech_to_text_service_couldnt_transcribe_the({}, { locale });
    }
    return error.message;
  }
  return m.composer_states_couldnt_transcribe_the_recording({}, { locale });
}

/** Tells the operator that some parts failed and that their audio is kept for a retry. */
export function untranscribedMessage(failed: number, error: unknown, locale: Locale): string {
  const parts =
    failed === 1
      ? m.composer_states_1_part({}, { locale })
      : m.composer_states_failed_parts({ failed }, { locale });
  return m.composer_states_parts_of_the_dictation_couldnt_be_transcribed_detail1(
    {
      parts,
      detail1: transcriptionErrorMessage(error, locale),
    },
    { locale }
  );
}

export function dictationLimitNotice(locale: Locale): string {
  return session_actions_dictation_paused_at_the_minutes_minute_limit_everything(
    { minutes: MAX_RECORDING_MS / 60_000 },
    { locale }
  );
}
