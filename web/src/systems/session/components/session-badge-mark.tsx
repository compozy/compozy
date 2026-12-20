import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import type * as React from "react";

import { StateGlyph, type StateGlyphState } from "@compozy/ui";

import { cn } from "@/lib/utils";

import { sessionBadgeSignal } from "../lib/session-badge";
import type { SessionWaitingOn } from "../lib/session-pull-request";
import type { SessionDescendantsEscalation } from "../types";

/**
 * The two rendered scales of the one badge dictionary
 * (`lib/session-badge.ts`), both drawn with the shared `StateGlyph`: a 12 px
 * mark for list rows and a 14 px mark on an 18 px footprint for bell rows,
 * toasts, palette rows, and the window status line. Both carry the exact state
 * token as an accessible label, so no state is conveyed by colour alone.
 */

export interface SessionBadgeMarkProps extends Omit<React.ComponentProps<"span">, "children"> {
  badge: string | null | undefined;
  /** Why a `waiting` session waits (the daemon's `waiting_on`); picks the parked glyph. */
  waitingOn?: SessionWaitingOn | null;
  /** A child session or subagent below the row is running (#1926). */
  descendantsRunning?: boolean;
  /**
   * A folded annotated branch below escalates (US-018): the mark draws `attention` over every
   * other own state, and `failed` over a state that does not escalate.
   */
  descendantsEscalation?: SessionDescendantsEscalation | null;
}

/**
 * Escalations a running descendant never covers: needs you, failed and stuck keep
 * their tone. Every other own state (done, idle, stopped, waiting on sessions,
 * monitoring) lifts to `running`, so running work below always shows here; the
 * state word on line 2 still names the row's own state.
 */
const ESCALATION_STATES: ReadonlySet<StateGlyphState> = new Set(["attention", "failed"]);

/** What the row-scale mark draws once descendants below it are taken into account. */
interface DescendantOverlay {
  /** The glyph the row draws: its own state, or the descendant state that outranks it. */
  glyph: StateGlyphState;
  /** Suffix for the accessible label, empty when the row shows its own state. */
  below: string;
  /** `data-descendants` value: the drawn descendant state, if any. */
  descendants: SessionDescendantsEscalation | "running" | undefined;
}

/**
 * A descendant that needs you outranks the row's failure. A failure below outranks the rest.
 * Running work below lifts every state that does not escalate.
 */
function descendantOverlay(
  ownState: StateGlyphState,
  descendantsRunning: boolean,
  descendantsEscalation: SessionDescendantsEscalation | null,
  locale: Locale = getLocale()
): DescendantOverlay {
  const own = ESCALATION_STATES.has(ownState);
  if (descendantsEscalation === "attention" && ownState !== "attention") {
    return {
      glyph: "attention",
      below: m.transcript_needs_you_below({}, { locale }),
      descendants: "attention",
    };
  }
  if (descendantsEscalation === "failed" && !own) {
    return {
      glyph: "failed",
      below: m.transcript_failed_below({}, { locale }),
      descendants: "failed",
    };
  }
  if (descendantsRunning && ownState !== "running" && !own) {
    return {
      glyph: "running",
      below: m.transcript_working_below({}, { locale }),
      descendants: "running",
    };
  }
  return { glyph: ownState, below: "", descendants: undefined };
}

/**
 * Row-scale mark: the state glyph + an accessible state token. The sidebar's one
 * "work is running" column, so a session with running descendants draws the running
 * glyph unless its own state escalates; its badge token stays its own.
 */
export function SessionBadgeMark({
  badge,
  waitingOn,
  descendantsRunning = false,
  descendantsEscalation = null,
  className,
  ...props
}: SessionBadgeMarkProps) {
  const locale = useLocale();

  const signal = sessionBadgeSignal(badge, waitingOn, locale);
  const overlay = descendantOverlay(
    signal.state,
    descendantsRunning,
    descendantsEscalation,
    locale
  );
  return (
    <span
      role="img"
      aria-label={m.transcript_session_badge_with_overlay(
        { label: signal.label, below: overlay.below },
        { locale }
      )}
      data-badge={signal.label}
      data-waiting-on={signal.label === "waiting" ? (waitingOn ?? "sessions") : undefined}
      data-descendants={overlay.descendants}
      className={cn("grid size-3 shrink-0 place-items-center", className)}
      {...props}
    >
      <StateGlyph size="sm" state={overlay.glyph} />
    </span>
  );
}

export interface SessionBadgeGlyphProps extends Omit<React.ComponentProps<"span">, "children"> {
  badge: string | null | undefined;
  waitingOn?: SessionWaitingOn | null;
}

/** 18 px footprint — the bell, toast, palette, and status-line scale. */
export function SessionBadgeGlyph({
  badge,
  waitingOn,
  className,
  ...props
}: SessionBadgeGlyphProps) {
  const locale = useLocale();

  const signal = sessionBadgeSignal(badge, waitingOn, locale);
  return (
    <span
      role="img"
      aria-label={m.transcript_session_badge_label({ label: signal.label }, { locale })}
      data-badge={signal.label}
      className={cn("grid size-4.5 shrink-0 place-items-center", className)}
      {...props}
    >
      <StateGlyph state={signal.state} />
    </span>
  );
}
