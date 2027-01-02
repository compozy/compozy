import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { ArrowRight, TriangleAlert } from "@compozy/ui/icons";
import type * as React from "react";

import { Button, cn, StateGlyph } from "@compozy/ui";

import { sessionAttentionReason } from "../lib/session-attention-reason";
import { isInterruptedByRestart, sessionBadgeOf, sessionSignal } from "../lib/session-badge";
import { SESSION_TONE_WORD_CLASS, sessionBadgeWordClass } from "../lib/session-badge-classes";
import type { SessionMoveStatusPhase } from "../lib/session-move-view";
import type { SessionOriginView } from "../lib/session-origin";
import { sessionWaitingOn } from "../lib/session-pull-request";
import { SessionBadgeGlyph } from "./session-badge-mark";
import { SessionOriginPill } from "./session-origin-pill";
import type { SessionPayload } from "../types";

export interface SessionStatusLineProps extends Omit<React.ComponentProps<"span">, "children"> {
  session: SessionPayload;
  /** The document-head variant renders state as the leading mark instead. */
  showState?: boolean;
  /** A continued or forked session's origin, rendered as a pill after the state. */
  origin?: SessionOriginView | null;
  onOpenOriginSource?: (sessionId: string) => void;
  /** Renders the origin in its short session-head form (`SessionOriginPill` `compact`). */
  compactOrigin?: boolean;
  /** A move to another computer that has not finished yet (`_uiux.md` S3). */
  move?: SessionStatusMove | null;
  /** The computer an archived moved copy points to: "Moved to {name}" replaces "Archived". */
  movedTo?: string | null;
}

/** A move to another computer that has not finished (`sessionMoveStatusPhase`). */
export interface SessionStatusMove {
  phase: SessionMoveStatusPhase;
  targetName: string;
  /** Cancel (`after-turn`) or Review (`review`). */
  onAction?: () => void;
}

const MOVE_WORDS = (
  locale: Locale
): Record<SessionStatusMove["phase"], (target: string) => string> => ({
  "after-turn": target => m.transcript_moves_to_target_after_this_turn({ target }, { locale }),
  review: target => m.transcript_move_to_target_needs_your_review({ target }, { locale }),
  moving: target => m.transcript_moving_to_target({ target }, { locale }),
  waiting: target => m.transcript_waiting_for_target_to_start_the_session({ target }, { locale }),
});

const MOVE_ACTION = (locale: Locale): Partial<Record<SessionStatusMove["phase"], string>> => ({
  get "after-turn"() {
    return m.transcript_cancel({}, { locale });
  },
  get review() {
    return m.transcript_review({}, { locale });
  },
});

function SessionStatusMoveWord({ move }: { move: SessionStatusMove }) {
  const locale = useLocale();

  const action = MOVE_ACTION(locale)[move.phase];
  const isReview = move.phase === "review";
  const hasAction = action !== undefined && move.onAction !== undefined;
  return (
    <span
      className={cn(
        "inline-flex h-pill-sm min-w-0 items-center gap-1.5 rounded-pill ps-2 text-eyebrow leading-none",
        hasAction ? "pe-0.5" : "pe-2",
        isReview ? "bg-attn-tint text-attn" : "bg-info-tint text-fg-2"
      )}
      data-testid="session-status-move"
    >
      {isReview ? (
        <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-attn" />
      ) : (
        <StateGlyph size="sm" state={move.phase === "moving" ? "running" : "queued"} />
      )}
      <span
        className={cn(
          "truncate font-medium",
          isReview ? SESSION_TONE_WORD_CLASS.attn : "text-fg-2"
        )}
      >
        {MOVE_WORDS(locale)[move.phase](move.targetName)}
      </span>
      {hasAction ? (
        <Button
          className={cn(
            "h-pill-xs rounded-pill px-2 text-eyebrow font-medium leading-none",
            isReview
              ? "bg-attn/15 text-attn hover:bg-attn/25"
              : "bg-surface-2 text-fg hover:bg-selected"
          )}
          onClick={move.onAction}
          size="xs"
          type="button"
          variant="ghost"
        >
          {action}
        </Button>
      ) : null}
    </span>
  );
}

/**
 * Session lineage and lifecycle for window chrome: the state word (document
 * windows move it to the leading mark, `showState={false}`, keeping it for
 * assistive tech), the Continue/Fork origin pill, a move to another computer that
 * has not finished, and the archived word. Agent, provider and time live in the
 * session list; the topbar status zone spends its width on the PR chip instead
 * (`_uiux.md` S1).
 */
export function SessionStatusLine({
  className,
  session,
  showState = true,
  origin = null,
  onOpenOriginSource,
  compactOrigin = false,
  move = null,
  movedTo = null,
  ...props
}: SessionStatusLineProps) {
  const locale = useLocale();

  const badge = sessionBadgeOf(session);
  const waitingOn = sessionWaitingOn(session);
  const signal = sessionSignal(session, locale);
  const reason = isInterruptedByRestart(session)
    ? sessionAttentionReason(session, badge, locale)
    : null;
  const archived = session.archived_at !== null && !movedTo;
  // A moved copy is sealed: it has no runtime, so "Moved to {name}" is its whole state (S8).
  const hasRuntime = !movedTo;

  return (
    <span
      data-testid="session-status-meta"
      className={cn(
        "flex h-(--size-avatar-sm) min-w-0 flex-wrap content-start items-center gap-x-2.5 overflow-hidden",
        className
      )}
      {...props}
    >
      {hasRuntime && showState ? (
        <span className="inline-flex min-w-0 max-w-full items-center gap-1.5">
          <SessionBadgeGlyph badge={badge} data-testid="agent-status-dot" waitingOn={waitingOn} />
          <span
            data-testid="session-status-badge"
            data-badge={signal.label}
            className={cn("shrink-0 text-eyebrow", sessionBadgeWordClass(badge, waitingOn, locale))}
          >
            {signal.displayLabel}
          </span>
          {reason ? (
            <span
              className="min-w-0 truncate text-eyebrow text-subtle"
              data-testid="session-status-reason"
              title={reason.detail}
            >
              {reason.summary}
            </span>
          ) : null}
        </span>
      ) : null}
      {hasRuntime && !showState ? (
        <span className="sr-only">
          {m.transcript_session_status({}, { locale })} {signal.displayLabel}
          {reason ? `. ${reason.summary}` : null}
        </span>
      ) : null}
      {origin ? (
        <SessionOriginPill
          compact={compactOrigin}
          onOpenSource={onOpenOriginSource}
          origin={origin}
        />
      ) : null}
      {move ? <SessionStatusMoveWord move={move} /> : null}
      {movedTo ? (
        <span
          className="inline-flex min-w-0 items-center gap-1 text-eyebrow text-subtle"
          data-testid="session-status-moved"
        >
          <ArrowRight aria-hidden="true" className="size-3 shrink-0" />
          <span className="truncate">
            {m.transcript_moved_to({}, { locale })} {movedTo}
          </span>
        </span>
      ) : null}
      {archived ? (
        <span data-testid="session-status-archived" className="text-eyebrow text-subtle">
          {m.transcript_archived({}, { locale })}
        </span>
      ) : null}
    </span>
  );
}
