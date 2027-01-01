import { steerMarker, type SteerMarkerKind } from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
// Steer markers (VC-07): how the operator's message reached the turn, read from
// the daemon's own transcript markers — never inferred from the bubble.

import { CornerDownRight, ListPlus, Scissors } from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

import type { TranscriptMarkerPayload } from "../types";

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
export function steerMetaText(kind: SteerMarkerKind, locale: Locale): string {
  return META_TEXT(locale)[kind];
}

/** The verb glyph of the meta line: steer, interrupt-and-replace, or the queue. */
export function steerMetaGlyph(kind: SteerMarkerKind): LucideIcon {
  if (kind === "interrupt_fallback") return Scissors;
  if (kind === "queued") return ListPlus;
  return CornerDownRight;
}

/** The steer marker as the transcript draws it, or `null` for any other marker. */
export function steerMarkerView(
  marker: TranscriptMarkerPayload,
  locale: Locale
): SteerMarkerView | null {
  const steer = steerMarker(marker);
  if (!steer) return null;
  const { kind, queuePosition: position } = steer;
  return {
    kind,
    icon: steerMetaGlyph(kind),
    text: steerMetaText(kind, locale),
    meta: position === null ? null : m.transcript_status_was_position({ position }, { locale }),
  };
}
