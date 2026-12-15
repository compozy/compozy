import {
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

export interface VoiceStatus {
  enabled: boolean;
  maxBytes: number;
  /** `session.voice.language`; empty lets the on-device engine use the browser language. */
  language: string;
}

export type VoiceLocalModelState = "absent" | "downloading" | "ready" | "failed";

export interface VoiceLocalModel {
  state: VoiceLocalModelState;
  downloadedBytes: number;
  totalBytes: number;
  error: string;
}

export class VoiceTranscriptionError extends Error {
  constructor(
    message: string,
    public readonly statusCode?: number
  ) {
    super(message);
    this.name = "VoiceTranscriptionError";
  }
}

export async function fetchVoiceStatus(
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<VoiceStatus> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/voice", { signal });
  if (apiRequestFailed(response, error)) {
    throw new VoiceTranscriptionError(
      defaultApiErrorMessage("Couldn't read dictation status", response, error),
      response.status
    );
  }
  const payload = requireResponseData(data, response, "Couldn't read dictation status");
  return {
    enabled: payload.enabled,
    maxBytes: payload.max_bytes,
    language: payload.language ?? "",
  };
}

const localModelStates: readonly VoiceLocalModelState[] = [
  "absent",
  "downloading",
  "ready",
  "failed",
];

function toLocalModel(payload: {
  state: string;
  downloaded_bytes: number;
  total_bytes: number;
  error?: string;
}): VoiceLocalModel {
  const state = localModelStates.find(known => known === payload.state) ?? "failed";
  return {
    state,
    downloadedBytes: payload.downloaded_bytes,
    totalBytes: payload.total_bytes,
    error: payload.error ?? "",
  };
}

/**
 * The on-device model always lives on the daemon serving this page, whichever computer the
 * session runs on, because the browser loads it from there.
 */
export async function fetchVoiceLocalModel(signal?: AbortSignal): Promise<VoiceLocalModel> {
  const { data, error, response } = await apiClientFor(undefined).GET("/api/voice/local-model", {
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new VoiceTranscriptionError(
      defaultApiErrorMessage("Couldn't read the dictation model", response, error),
      response.status
    );
  }
  return toLocalModel(requireResponseData(data, response, "Couldn't read the dictation model"));
}

/** Starts the download the operator agreed to; the daemon verifies every file before keeping it. */
export async function downloadVoiceLocalModel(): Promise<VoiceLocalModel> {
  const { data, error, response } = await apiClientFor(undefined).POST("/api/voice/local-model");
  if (apiRequestFailed(response, error)) {
    throw new VoiceTranscriptionError(
      defaultApiErrorMessage("Couldn't download the dictation model", response, error),
      response.status
    );
  }
  return toLocalModel(requireResponseData(data, response, "Couldn't download the dictation model"));
}

/** Stops a running download and deletes the model from the daemon. */
export async function removeVoiceLocalModel(): Promise<VoiceLocalModel> {
  const { data, error, response } = await apiClientFor(undefined).DELETE("/api/voice/local-model");
  if (apiRequestFailed(response, error)) {
    throw new VoiceTranscriptionError(
      defaultApiErrorMessage("Couldn't remove the dictation model", response, error),
      response.status
    );
  }
  return toLocalModel(requireResponseData(data, response, "Couldn't remove the dictation model"));
}

const recordingExtensions: Record<string, string> = {
  "audio/webm": "webm",
  "audio/ogg": "ogg",
  "audio/mp4": "m4a",
  "audio/aac": "m4a",
  "audio/mpeg": "mp3",
  "audio/wav": "wav",
};

function recordingFilename(type: string): string {
  const base = type.split(";")[0]?.trim().toLowerCase() ?? "";
  return `recording.${recordingExtensions[base] ?? "webm"}`;
}

/**
 * Multipart upload of one recording. As with attachments, the generated body types the
 * binary field as `string`, so the live Blob goes through a FormData `bodySerializer`.
 */
export async function transcribeVoiceRecording(
  recording: Blob,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<string> {
  const filename = recordingFilename(recording.type);
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/voice/transcriptions",
    {
      body: { file: filename },
      bodySerializer: () => {
        const form = new FormData();
        form.append("file", recording, filename);
        return form;
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throw new VoiceTranscriptionError(
      defaultApiErrorMessage("Couldn't transcribe the recording", response, error),
      response.status
    );
  }
  return requireResponseData(data, response, "Couldn't transcribe the recording").text;
}
