import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * Pure view model for one board card (`_uiux.md` S5, US-013/US-014). The card
 * shows at most one status: the needs-you reason first, else the shared PR
 * pill, then the current tool if the session has no PR status. Color
 * marks only a decision or readiness.
 */
import type { PillTone, StateGlyphState } from "@compozy/ui";

import { annotatedGroupSummary } from "./session-annotated-fold";
import { pullRequestPill, pullRequestShape, type PullRequestShape } from "./pull-request-signal";
import type { SessionBoardColumnId, SessionBoardPayload } from "./session-board-contract";
import { ENDED_EARLY_ATTENTION, TURN_FAILED_ATTENTION } from "./session-attention-reason";
import { isInterruptedByRestart, sessionSignal } from "./session-badge";
import { type SessionOriginKind, sessionOriginView } from "./session-origin";
import { getBackFromLaterReason } from "./session-attention-reason";
import { quotaWaitSpoken, quotaWaitWord, sessionWaitsForQuota } from "./session-quota-wait";
import { sessionRowTool } from "./session-running";
import { pendingPermissionCount } from "./session-pending-interactions";

export interface SessionBoardCardStatus {
  label: string;
  tone: PillTone;
}

export type SessionBoardPrShape = PullRequestShape;

export interface SessionBoardCardMeta {
  /** PR shape when the card names a PR; a bare branch otherwise. */
  shape: SessionBoardPrShape | "branch" | null;
  branch: string | null;
  number: number | null;
  /** All projects without a PR: the workspace name takes the meta slot. */
  workspaceName: string | null;
}

export interface SessionBoardCardRollup {
  total: number;
  needsYou: boolean;
  /** Per-column counts for the tooltip, in board order. */
  breakdown: { label: string; count: number }[];
}

/**
 * The card's lineage line. A child names its parent; a fork or continuation is a
 * top-level session, so it names its source as provenance instead.
 */
export interface SessionBoardCardLineage {
  kind: "child" | SessionOriginKind;
  /** `Child of` / `Forked from` / `Continued from`, ahead of the title in the card's name. */
  verb: string;
  title: string;
}

export interface SessionBoardCardWaiting {
  glyph: StateGlyphState;
  word: string;
  /** The words for the card's name, when the visible ones hold a countdown. */
  spoken?: string;
}

function needsYouReason(
  session: SessionBoardPayload,
  locale: Locale
): SessionBoardCardStatus | null {
  // The badge leads: a failure or a pending answer outranks the return, as the
  // daemon's badge order does. Only the plain needs-attention badge a return
  // date leaves behind reads "Back from Later".
  switch (session.badge) {
    case "failed":
      return { label: m.session_list_failed({}, { locale }), tone: "destructive" };
    case "waiting-for-auth":
      return { label: m.session_list_auth({}, { locale }), tone: "attn" };
    case "waiting-for-input":
      return pendingPermissionCount(session) > 0
        ? { label: m.session_list_approval({}, { locale }), tone: "attn" }
        : { label: m.session_list_input({}, { locale }), tone: "attn" };
    case "needs-attention":
      if (session.returned_from_later_at)
        return { label: getBackFromLaterReason({}, { locale }), tone: "attn" };
      if (isInterruptedByRestart(session))
        return { label: sessionSignal(session, locale).displayLabel, tone: "attn" };
      if (session.attention === ENDED_EARLY_ATTENTION)
        return { label: m.session_list_stopped_early({}, { locale }), tone: "attn" };
      if (session.attention === TURN_FAILED_ATTENTION)
        return { label: m.session_list_turn_failed({}, { locale }), tone: "attn" };
      return { label: sessionSignal(session, locale).displayLabel, tone: "attn" };
    default:
      return null;
  }
}

function pullRequestStatus(
  session: SessionBoardPayload,
  locale: Locale
): SessionBoardCardStatus | null {
  return pullRequestPill(session.pull_request, session.pull_request_lookup, locale);
}

export function sessionBoardCardStatus(
  session: SessionBoardPayload,
  column: SessionBoardColumnId | undefined = session.board_column,
  locale: Locale = getLocale()
): SessionBoardCardStatus | null {
  if (column === "needs_you")
    return needsYouReason(session, locale) ?? pullRequestStatus(session, locale);
  const tool = column === "working" && sessionRowTool(session);
  return pullRequestStatus(session, locale) ?? (tool ? { label: tool, tone: "neutral" } : null);
}

export function sessionBoardCardMeta(
  session: SessionBoardPayload,
  workspaceName: string | null
): SessionBoardCardMeta {
  const shape = session.pull_request ? pullRequestShape(session.pull_request) : null;
  const branch = session.branch?.trim() || null;
  if (workspaceName !== null && shape === null) {
    return { shape: null, branch: null, number: null, workspaceName };
  }
  if (shape !== null) {
    return { shape, branch, number: session.pull_request!.number, workspaceName: null };
  }
  return { shape: branch ? "branch" : null, branch, number: null, workspaceName: null };
}

export function sessionBoardCardRollup(
  session: SessionBoardPayload,
  locale: Locale = getLocale()
): SessionBoardCardRollup | null {
  const children = session.children;
  if (!children || children.total <= 0) return null;
  return {
    total: children.total,
    needsYou: children.needs_you > 0,
    breakdown: [
      { label: m.session_list_needs_you({}, { locale }), count: children.needs_you },
      { label: m.session_list_working({}, { locale }), count: children.working },
      { label: m.session_list_waiting({}, { locale }), count: children.waiting },
      { label: m.session_list_in_review({}, { locale }), count: children.in_review },
      { label: m.session_list_done({}, { locale }), count: children.done },
    ],
  };
}

export function sessionBoardCardLineage(
  session: SessionBoardPayload,
  locale: Locale = getLocale()
): SessionBoardCardLineage | null {
  const title = session.parent_title?.trim() ?? "";
  // An unreadable source has no title, but the origin still names it, as the
  // transcript divider does (its agent for a continuation, else its id).
  const origin = sessionOriginView(session, title ? { title } : null, locale);
  if (origin !== null) {
    return { kind: origin.kind, verb: origin.verb, title: origin.dividerSubject };
  }
  return title ? { kind: "child", verb: m.session_list_child_of({}, { locale }), title } : null;
}

/** A parked card's footer names the wake source it waits on (Waiting column, #1075). */
export function sessionBoardCardWaiting(
  session: SessionBoardPayload,
  locale: Locale = getLocale(),
  now: number = Date.now()
): SessionBoardCardWaiting | null {
  if (session.badge !== "waiting") return null;
  if (sessionWaitsForQuota(session)) {
    const until = session.quota_wait?.until;
    return {
      glyph: "delegated",
      word: quotaWaitWord(until, now, locale),
      spoken: quotaWaitSpoken(until, now, locale),
    };
  }
  if (session.restart?.state === "continuing")
    return { glyph: "delegated", word: sessionSignal(session, locale).displayLabel };
  return session.waiting_on === "monitor"
    ? { glyph: "monitoring", word: m.session_list_monitoring({}, { locale }) }
    : { glyph: "delegated", word: m.session_list_waiting({}, { locale }) };
}

/** The lead of an extension group reads the same line as its list row. */
export function sessionBoardCardGroup(
  session: SessionBoardPayload,
  locale: Locale = getLocale()
): ReturnType<typeof annotatedGroupSummary> {
  return annotatedGroupSummary(session, undefined, locale);
}

/** `done` is the daemon's finished-unseen class: the card carries the unread dot. */
export function sessionBoardCardUnread(session: SessionBoardPayload): boolean {
  return session.badge === "done";
}
