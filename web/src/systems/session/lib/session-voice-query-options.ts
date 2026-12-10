import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import { fetchVoiceLocalModel, fetchVoiceStatus } from "../adapters/session-voice-api";
import { localEngineSupported } from "./voice-local-engine";
import { sessionKeys } from "./query-keys";

/**
 * Whether the composer offers dictation. The value comes from `session.voice` in the
 * daemon config, which changes only with a daemon restart, so one read per mount is enough.
 */
export function voiceStatusOptions(computerId?: ComputerId) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).voiceStatus(),
    queryFn: ({ signal }) => fetchVoiceStatus(signal, computerId),
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** The on-device model's download; polled every second while a download runs. */
export function voiceLocalModelOptions(polling: boolean) {
  return queryOptions({
    queryKey: sessionKeys.voiceLocalModel(),
    queryFn: ({ signal }) => fetchVoiceLocalModel(signal),
    staleTime: polling ? 0 : 60_000,
    refetchInterval: polling ? 1_000 : false,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** WebGPU support does not change while the page is open. */
export function voiceLocalSupportOptions() {
  return queryOptions({
    queryKey: sessionKeys.voiceLocalSupport(),
    queryFn: localEngineSupported,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
