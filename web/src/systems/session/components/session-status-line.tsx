import { ArrowRight, TriangleAlert } from "@compozy/ui/icons";
import type * as React from "react";

import { Button, cn, StateGlyph } from "@compozy/ui";

import { sessionBadgeOf, sessionBadgeSignal } from "../lib/session-badge";
import { SESSION_TONE_WORD_CLASS, sessionBadgeWordClass } from "../lib/session-badge-classes";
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
  /** A move to another computer that has not finished yet (`_uiux.md` S3). */
  move?: SessionStatusMove | null;
  /** The computer an archived moved copy points to: "Moved to {name}" replaces "Archived". */
  movedTo?: string | null;
}

/**
 * `after-turn` waits for the running turn; `review` asks again because the writers changed (Q21);
 * `moving` runs; `waiting` is committed and waits for the target to start the session.
 */
export interface SessionStatusMove {
  phase: "after-turn" | "review" | "moving" | "waiting";
  targetName: string;
  /** Cancel (`after-turn`) or Review (`review`). */
  onAction?: () => void;
}

const MOVE_WORDS: Record<SessionStatusMove["phase"], (target: string) => string> = {
  "after-turn": target => `Moves to ${target} after this turn`,
  review: target => `Move to ${target} needs your review`,
  moving: target => `Moving to ${target}…`,
  waiting: target => `Waiting for ${target} to start the session`,
};

const MOVE_ACTION: Partial<Record<SessionStatusMove["phase"], string>> = {
  "after-turn": "Cancel",
  review: "Review",
};

function SessionStatusMoveWord({ move }: { move: SessionStatusMove }) {
  const action = MOVE_ACTION[move.phase];
  const isReview = move.phase === "review";
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5 rounded-pill px-2 py-0.5 text-eyebrow",
        isReview ? "bg-attn-tint text-attn" : "bg-info-tint text-fg-2"
      )}
      data-testid="session-status-move"
    >
      {isReview ? (
        <TriangleAlert aria-hidden="true" className="size-3 shrink-0 text-attn" />
      ) : (
        <StateGlyph
          size="sm"
          state={move.phase === "moving" ? "running" : "queued"}
        />
      )}
      <span
        className={cn(
          "truncate font-medium",
          isReview ? SESSION_TONE_WORD_CLASS.attn : "text-fg-2"
        )}
      >
        {MOVE_WORDS[move.phase](move.targetName)}
      </span>
      {action && move.onAction ? (
        <Button
          className={cn(
            "h-5 rounded-pill px-2 text-eyebrow font-medium",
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
  move = null,
  movedTo = null,
  ...props
}: SessionStatusLineProps) {
  const badge = sessionBadgeOf(session);
  const waitingOn = sessionWaitingOn(session);
  const signal = sessionBadgeSignal(badge, waitingOn);
  const archived = session.archived_at !== null && !movedTo;

  return (
    <span
      data-testid="session-status-meta"
      className={cn(
        "flex h-(--size-avatar-sm) min-w-0 flex-wrap content-start items-center gap-x-2.5 overflow-hidden",
        className
      )}
      {...props}
    >
      {showState ? (
        <span className="inline-flex shrink-0 items-center gap-1.5">
          <SessionBadgeGlyph badge={badge} data-testid="agent-status-dot" waitingOn={waitingOn} />
          <span
            data-testid="session-status-badge"
            data-badge={signal.label}
            className={cn("text-eyebrow", sessionBadgeWordClass(badge, waitingOn))}
          >
            {signal.displayLabel}
          </span>
        </span>
      ) : (
        <span className="sr-only">Session status: {signal.displayLabel}</span>
      )}
      {origin ? <SessionOriginPill onOpenSource={onOpenOriginSource} origin={origin} /> : null}
      {move ? <SessionStatusMoveWord move={move} /> : null}
      {movedTo ? (
        <span
          className="inline-flex min-w-0 items-center gap-1 text-eyebrow text-subtle"
          data-testid="session-status-moved"
        >
          <ArrowRight aria-hidden="true" className="size-3 shrink-0" />
          <span className="truncate">Moved to {movedTo}</span>
        </span>
      ) : null}
      {archived ? (
        <span data-testid="session-status-archived" className="text-eyebrow text-subtle">
          Archived
        </span>
      ) : null}
    </span>
  );
}
