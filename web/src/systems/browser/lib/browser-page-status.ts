import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { formatRelativeTime } from "@compozy/ui";
import type { BrowserCloseReason } from "../types";

export interface ClosedTabFacts {
  reason?: BrowserCloseReason;
  /** The session that closed the tab, if the daemon knows it. */
  agent?: string;
  title?: string;
  closedAt?: string;
}

function closedTitle({ reason, agent }: ClosedTabFacts, locale: Locale) {
  if (reason === "closed_by_user") return m.browser_you_closed_this_tab_label({}, { locale });
  if (reason === "closed_by_agent")
    return m.browser_agent_closed_this_tab(
      { agent: agent || m.browser_an_agent({}, { locale }) },
      { locale }
    );
  return m.browser_this_tab_closed({}, { locale });
}

const causes: Partial<Record<BrowserCloseReason, typeof m.browser_the_loop_stopped>> = {
  navigation_blocked: m.browser_the_browser_blocked_this_popup,
  idle: m.browser_this_tab_closed_after_a_period_of_inactivity,
  loop_cancelled: m.browser_the_loop_stopped,
  loop_ended: m.browser_this_tab_closed_when_its_loop_finished,
  profile_cleared: m.browser_the_browser_profile_was_cleared,
  session_archived: m.browser_this_tab_closed_when_its_session_was_archived,
  runtime_switch: m.browser_this_tab_moved_to_another_runtime,
  crashed: m.browser_the_browser_stopped_unexpectedly,
};

/** The text of a link to a closed tab: who closed it, and which page it was. */
export function closedTabText(facts: ClosedTabFacts, locale: Locale = getLocale()) {
  const { reason, title, closedAt } = facts;
  const cause = reason && causes[reason]?.({}, { locale });
  const time = closedAt && formatRelativeTime(closedAt, undefined, locale);
  const page =
    title && time
      ? m.browser_title_closed_time({ title, time }, { locale })
      : title && m.browser_title_sentence({ title }, { locale });
  return {
    title: closedTitle(facts, locale),
    description: [cause, page].filter(Boolean).join(" ") || undefined,
  };
}

/** The code of Chromium for a page that a rule of the Browser or a hook refused. */
export const BLOCKED_LOAD_CODE = "net::ERR_BLOCKED_BY_CLIENT";

/** Reports if a page that streams can move to the desktop app. */
export function canUseThisComputer(
  page: {
    canUseDesktop: boolean;
    desktop: boolean;
    incognito: boolean;
    remote: boolean;
    viewer: boolean;
  },
  reason?: string
) {
  return (
    page.canUseDesktop &&
    !page.desktop &&
    !page.incognito &&
    !page.remote &&
    !page.viewer &&
    reason !== "remote"
  );
}

/** How long a closed tab can return. */
const REOPEN_WINDOW_MS = 7 * 24 * 60 * 60 * 1000;

export type ReopenBlock = "private" | "profile_cleared" | "expired" | "session_ended" | "unknown";

/**
 * Why the daemon does not return a closed tab, from what this client knows of it. The refusal
 * itself has one code for every cause.
 */
export function reopenBlock(
  { reason, closedAt }: ClosedTabFacts,
  { private: secret, now }: { private: boolean; now: number }
): ReopenBlock {
  if (secret) return "private";
  if (reason === "profile_cleared") return "profile_cleared";
  if (reason === "session_archived" || reason === "session_deleted") return "session_ended";
  return closedAt && now - Date.parse(closedAt) > REOPEN_WINDOW_MS ? "expired" : "unknown";
}

/** Why a closed tab cannot return. The page address stays in the journal, except for a private tab. */
export function goneTabText(block: ReopenBlock, locale: Locale = getLocale()) {
  return {
    private: m.browser_it_was_a_private_tab_nothing_of_it,
    profile_cleared: m.browser_its_browser_profile_was_cleared_the_address_is,
    expired: m.browser_it_closed_more_than_7_days_ago_the,
    session_ended: m.browser_its_session_was_archived_or_deleted_the_address,
    unknown: m.browser_the_address_is_still_in_the_journal,
  }[block]({}, { locale });
}

export interface TabLimit {
  /** Pages that are awake now. */
  awake?: number;
  limit: number;
}

export function tabLimitText({ awake, limit }: TabLimit, locale: Locale = getLocale()) {
  const count = (awake ?? limit).toLocaleString(locale);
  return m.browser_count_pages_are_in_use_now_close_one({ count }, { locale });
}
