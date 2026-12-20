import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// Steer markers (VC-07): how the operator's message reached the turn, read from
// the daemon's own transcript markers — never inferred from the bubble.

import { CornerDownRight, ListPlus, Scissors } from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

import type { TranscriptMarkerPayload } from "../types";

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

export interface SteerMarkerView {
  kind: SteerMarkerKind;
  icon: LucideIcon;
  text: string;
  /** Trailing meta ("was #2") for a prompt that came from the queue. */
  meta: string | null;
}

const META_TEXT = (locale: Locale): Record<SteerMarkerKind, string> => ({
  get pending_boundary() {
    return m.transcript_status_steering_waiting_for_the_active_tool_to_finish({}, { locale });
  },
  get after_turn() {
    return m.transcript_status_steering_queued_until_the_turn_ends({}, { locale });
  },
  get injected() {
    return m.transcript_status_steered_delivered_into_the_live_turn({}, { locale });
  },
  get pending_injection() {
    return m.transcript_status_steered_the_agent_sees_it_when_the_current({}, { locale });
  },
  get interrupt_fallback() {
    return m.transcript_status_steered_interrupted_and_replaced({}, { locale });
  },
  get superseded() {
    return m.transcript_status_superseded_by_your_next_steer({}, { locale });
  },
  get queued() {
    return m.transcript_status_from_the_queue({}, { locale });
  },
});

/** The words of the meta line for a steer kind (VC-07). */
export function steerMetaText(kind: SteerMarkerKind, locale: Locale = getLocale()): string {
  return META_TEXT(locale)[kind];
}

/** The verb glyph of the meta line: steer, interrupt-and-replace, or the queue. */
export function steerMetaGlyph(kind: SteerMarkerKind): LucideIcon {
  if (kind === "interrupt_fallback") return Scissors;
  if (kind === "queued") return ListPlus;
  return CornerDownRight;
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
export function steerMarkerView(
  marker: TranscriptMarkerPayload,
  locale: Locale = getLocale()
): SteerMarkerView | null {
  let kind: SteerMarkerKind;
  let meta: string | null = null;
  switch (marker.kind) {
    case PROMPT_STEERED_MARKER: {
      const delivery = evidenceString(marker, "steer_delivery");
      kind =
        delivery === "pending_boundary" || delivery === "after_turn"
          ? delivery
          : delivery === "interrupt_fallback"
            ? "interrupt_fallback"
            : delivery === "pending_injection"
              ? "pending_injection"
              : "injected";
      break;
    }
    case PROMPT_SUPERSEDED_MARKER:
      kind = "superseded";
      break;
    case PROMPT_ACCEPTED_MARKER: {
      // The position is shown only when the daemon recorded one; never invented.
      const position = evidenceString(marker, "queue_position");
      kind = "queued";
      meta = position === null ? null : m.transcript_status_was_position({ position }, { locale });
      break;
    }
    default:
      return null;
  }
  return { kind, icon: steerMetaGlyph(kind), text: steerMetaText(kind, locale), meta };
}
