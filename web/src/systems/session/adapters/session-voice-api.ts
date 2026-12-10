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
  /** Re-send the recording while capturing to show interim text. */
  live: boolean;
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
  return { enabled: payload.enabled, maxBytes: payload.max_bytes, live: payload.live };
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
