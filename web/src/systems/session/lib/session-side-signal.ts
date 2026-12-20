import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
import type { StateGlyphState } from "@compozy/ui";

import type { SessionSideItem } from "../adapters/session-side-api";

/** The six side chat marks, highest priority first (`_uiux.md` §Signal & State Mapping). */
export type SideChatSignalKind = "needs_you" | "running" | "failed" | "unread" | "stopped" | "idle";

export interface SideChatSignal {
  kind: SideChatSignalKind;
  label: string;
  /** The `StateGlyph` state; null for the unread dot and for idle (no mark). */
  glyph: StateGlyphState | null;
}

type SignalFields = Pick<
  SessionSideItem,
  | "badge"
  | "has_failure"
  | "last_reply_revision"
  | "pending_clarify_count"
  | "pending_permission_count"
  | "prompting"
  | "state"
  | "subagent_summary"
>;

const NEEDS_YOU_BADGES = new Set(["waiting-for-auth", "waiting-for-input", "needs-attention"]);

/** A side chat, or one of its subagents, waits on a permission or an answer. */
export function sideChatNeedsYou(side: SignalFields): boolean {
  return (
    side.pending_permission_count > 0 ||
    side.pending_clarify_count > 0 ||
    NEEDS_YOU_BADGES.has(side.badge) ||
    (side.subagent_summary?.attention ?? 0) > 0
  );
}

/** A side chat answers, or one of its subagents still works. */
export function sideChatRunning(side: SignalFields): boolean {
  return side.prompting || side.badge === "running" || (side.subagent_summary?.live ?? 0) > 0;
}

/** Stop is offered while the side chat answers or a subagent works (`_uiux.md` S4). */
export const sideChatStoppable = sideChatRunning;

/**
 * Unread: the latest completed visible reply is not the one the operator saw. The revision is an
 * event sequence that restarts when the conversation is cleared, so a reply below the seen
 * revision is new too. The reply on screen is never unread, so a reply read live never flashes
 * the dot later (B-016, N-009).
 */
export function sideChatUnread(
  side: Pick<SessionSideItem, "last_reply_revision">,
  seenRevision: number,
  activeVisible: boolean
): boolean {
  return (
    !activeVisible && side.last_reply_revision > 0 && side.last_reply_revision !== seenRevision
  );
}

/** The one mark a side chat shows: needs you > working > failed > unread > stopped > idle. */
export function sideChatSignal(
  side: SignalFields,
  seenRevision: number,
  activeVisible: boolean,
  locale: Locale = getLocale()
): SideChatSignal {
  if (sideChatNeedsYou(side))
    return {
      kind: "needs_you",
      label: m.composer_states_needs_you({}, { locale }),
      glyph: "attention",
    };
  if (sideChatRunning(side))
    return { kind: "running", label: m.composer_states_working({}, { locale }), glyph: "running" };
  if (side.has_failure || side.badge === "failed") {
    return { kind: "failed", label: m.composer_states_failed({}, { locale }), glyph: "failed" };
  }
  if (sideChatUnread(side, seenRevision, activeVisible)) {
    return { kind: "unread", label: m.composer_states_unread_reply({}, { locale }), glyph: null };
  }
  if (side.state === "stopped" || side.badge === "stopped") {
    return { kind: "stopped", label: m.composer_states_stopped({}, { locale }), glyph: "stopped" };
  }
  return { kind: "idle", label: m.composer_states_idle({}, { locale }), glyph: null };
}
