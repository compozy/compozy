import type { SessionPayload, TranscriptMessage } from "@/systems/session/types";

import { transcriptPayload } from "./session-thread-story-transcripts";

const STREAM_ENCODER = new TextEncoder();

/**
 * The session's live stream as the daemon opens it: one `transcript_snapshot`
 * of the same transcript the REST page served, then the connection stays open.
 * Without it the transport reads "disconnected" after its grace and the
 * composer refuses every busy send before a request leaves — production truth
 * for a dead stream, not the state these scenes show.
 */
export function queueStoryStreamResponse(
  session: SessionPayload,
  transcript: TranscriptMessage[]
): Response {
  const snapshot = {
    ...transcriptPayload(transcript),
    reset: false,
    session_id: session.id,
    workspace_id: session.workspace_id,
  };
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(
        STREAM_ENCODER.encode(
          [
            ": storybook session stream",
            "",
            "event: transcript_snapshot",
            `data: ${JSON.stringify(snapshot)}`,
            "",
            "",
          ].join("\n")
        )
      );
    },
  });
  return new Response(stream, {
    headers: {
      "Cache-Control": "no-cache",
      Connection: "keep-alive",
      "Content-Type": "text/event-stream",
    },
    status: 200,
  });
}
