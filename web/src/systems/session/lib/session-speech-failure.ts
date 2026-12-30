import { isAgentEventPayload } from "@compozy/client-core";
import { isProviderFailureMarker } from "./provider-error";
import { isSessionErrorEvent } from "./runtime-activity-notice";
import { isRecord } from "./timeline-message-parts";

/** The durable provider marker can replace a raw error during transcript projection. */
export function isSpeechFailureEvent(event: unknown): boolean {
  if (!isAgentEventPayload(event)) return false;
  return (
    isSessionErrorEvent(event) ||
    isProviderFailureMarker(event) ||
    (event.type === "transcript_marker.created" &&
      isRecord(event.raw) &&
      event.raw.kind === "transcript_marker.provider_failure")
  );
}

/** Live messages and standalone projections may still carry their own failure event. */
export function speechMessageHasFailure(content: unknown): boolean {
  return (
    Array.isArray(content) &&
    content.some((part: unknown) => {
      if (!isRecord(part)) return false;
      return (
        (part.type === "data-compozy-event" ||
          (part.type === "data" && part.name === "compozy-event")) &&
        isSpeechFailureEvent(part.data)
      );
    })
  );
}

/** A canonical projection retains this fact without changing the displayed error or status. */
export function speechMessageHasFailedTurn(message: { metadata?: unknown }): boolean {
  const metadata = message.metadata;
  return (
    isRecord(metadata) && isRecord(metadata.custom) && metadata.custom.speechFailedTurn === true
  );
}
