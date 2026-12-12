/**
 * Composer dictation and on-device model states, shared by the voice views' gallery prototypes
 * and tests. Nothing here opens a microphone or reaches the daemon.
 */
import type { VoiceLocalModel } from "../adapters/session-voice-api";
import type { MicrophoneOption } from "../lib/voice-microphone";

const TOTAL_BYTES = 593_000_000;

/** The on-device model as `GET /api/voice/local-model` reports it, per settings-row state. */
export const VOICE_LOCAL_MODEL_FIXTURES = {
  absent: { state: "absent", downloadedBytes: 0, totalBytes: TOTAL_BYTES, error: "" },
  downloading: {
    state: "downloading",
    downloadedBytes: 241_000_000,
    totalBytes: TOTAL_BYTES,
    error: "",
  },
  ready: { state: "ready", downloadedBytes: TOTAL_BYTES, totalBytes: TOTAL_BYTES, error: "" },
  failed: {
    state: "failed",
    downloadedBytes: 0,
    totalBytes: TOTAL_BYTES,
    error: "content does not match the pinned digest",
  },
} as const satisfies Record<string, VoiceLocalModel>;

export const VOICE_MICROPHONE_OPTIONS: readonly MicrophoneOption[] = [
  { id: "", label: "System default" },
  { id: "headset", label: "Headset Microphone" },
  { id: "webcam", label: "Webcam Microphone" },
];

/** A spoken phrase as the recording meter draws it, oldest level first. */
export const VOICE_SPEECH_LEVELS: readonly number[] = [
  0.05, 0.08, 0.2, 0.42, 0.61, 0.55, 0.38, 0.22, 0.12, 0.3, 0.52, 0.74, 0.68, 0.47, 0.29, 0.15,
  0.09, 0.24, 0.46, 0.58, 0.4, 0.21, 0.1, 0.06,
];

/**
 * The recording length limit the prototypes show. The production constant lives beside the
 * recorder, whose module reaches the daemon client the gallery must not load.
 */
export const VOICE_RECORDING_LIMIT_MS = 1_800_000;
