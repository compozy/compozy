import type { ComputerId } from "@/lib/computer-scope";

import { transcribeVoiceRecording } from "../adapters/session-voice-api";
import { LIVE_PARTIAL_INTERVAL_MS } from "./voice-dictation-support";
import type { Part } from "./voice-dictation-types";
import type { VoicePartQueue } from "./voice-part-queue";

export interface InterimRequestOptions {
  part: Part;
  /** Container type of the part's chunks. */
  type: string;
  queue: VoicePartQueue;
  /** The interim request in flight, shared by every part of the dictation. */
  inFlight: { current: AbortController | null };
  computerId?: ComputerId;
  /** True when interim text is off or the dictation was dropped. */
  blocked: () => boolean;
}

/**
 * Returns the function that asks for the current part's interim text. MediaRecorder chunks
 * concatenated from the first one form a playable file, so a request sends the part so far and
 * gets its transcript to date. Requests wait while a finished part is in flight, keep to one at
 * a time and to one per `LIVE_PARTIAL_INTERVAL_MS`, unless `force` asks for one right away.
 */
export function interimRequester({
  part,
  type,
  queue,
  inFlight,
  computerId,
  blocked,
}: InterimRequestOptions): (force: boolean) => void {
  let lastAt = Date.now();
  return force => {
    const now = Date.now();
    if (blocked() || queue.busy) return;
    if (!force && (inFlight.current !== null || now - lastAt < LIVE_PARTIAL_INTERVAL_MS)) return;
    inFlight.current?.abort();
    lastAt = now;
    const abort = new AbortController();
    inFlight.current = abort;
    const token = queue.token();
    void transcribeVoiceRecording(new Blob(part.chunks, { type }), abort.signal, computerId)
      .then(text => {
        const interim = text.trim();
        if (!abort.signal.aborted && interim !== "") queue.setInterim(part.index, interim, token);
      })
      // Interim text is a preview: a failed one is replaced by the next or by the part's own
      // request, which keeps the audio if it fails.
      .catch(() => undefined)
      .finally(() => {
        if (inFlight.current === abort) inFlight.current = null;
      });
  };
}
