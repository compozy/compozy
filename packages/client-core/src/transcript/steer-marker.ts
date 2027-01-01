// Steer markers (VC-07): how the operator's message reached the turn, read from the daemon's own
// transcript markers, never inferred from the bubble. Each app writes the words.

import type { TranscriptMarkerPayload } from "./payloads";

export const PROMPT_STEERED_MARKER = "transcript_marker.prompt_steered";
export const PROMPT_SUPERSEDED_MARKER = "transcript_marker.prompt_superseded";
export const PROMPT_ACCEPTED_MARKER = "transcript_marker.prompt_accepted";

export type SteerMarkerKind =
  | "injected"
  | "pending_injection"
  | "pending_boundary"
  | "after_turn"
  | "interrupt_fallback"
  | "superseded"
  | "queued";

export interface SteerMarker {
  kind: SteerMarkerKind;
  /** The position that the daemon recorded for a prompt from the queue. Never invented. */
  queuePosition: string | null;
}

function evidenceString(marker: TranscriptMarkerPayload, key: string): string | null {
  const value = marker.evidence?.[key];
  if (typeof value === "number" && Number.isFinite(value)) return String(value);
  return typeof value === "string" && value.trim().length > 0 ? value.trim() : null;
}

/**
 * How the operator's message reached the turn (VC-07), from the daemon's own
 * markers: a steer delivered live, one the agent sees when the current tool
 * finishes, one that fell back to interrupt-and-replace, one superseded by a
 * later steer (never removed, US-001.EC-3), and a prompt dispatched from the
 * queue with the position it held. Anything else is not a steer marker.
 */
export function steerMarker(marker: TranscriptMarkerPayload): SteerMarker | null {
  switch (marker.kind) {
    case PROMPT_STEERED_MARKER: {
      const delivery = evidenceString(marker, "steer_delivery");
      const kind =
        delivery === "pending_boundary" ||
        delivery === "after_turn" ||
        delivery === "interrupt_fallback" ||
        delivery === "pending_injection"
          ? delivery
          : "injected";
      return { kind, queuePosition: null };
    }
    case PROMPT_SUPERSEDED_MARKER:
      return { kind: "superseded", queuePosition: null };
    case PROMPT_ACCEPTED_MARKER:
      return { kind: "queued", queuePosition: evidenceString(marker, "queue_position") };
    default:
      return null;
  }
}
