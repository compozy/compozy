import type { ComputerId } from "@/lib/computer-scope";
import { queryOptions } from "@tanstack/react-query";

import { fetchVoiceStatus } from "../adapters/session-voice-api";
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
