import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";

import type { SessionSearchUsed } from "./session-search-row";

interface UseWords {
  once: typeof m.session_list_search_read_once;
  times: typeof m.session_list_search_read_times;
}

const CHANGED: UseWords = {
  once: m.session_list_search_changed_once,
  times: m.session_list_search_changed_times,
};

const USE_WORDS: Record<SessionSearchUsed["action"], UseWords> = {
  read: { once: m.session_list_search_read_once, times: m.session_list_search_read_times },
  edit: CHANGED,
  write: CHANGED,
  delete: { once: m.session_list_search_deleted_once, times: m.session_list_search_deleted_times },
  move: { once: m.session_list_search_moved_once, times: m.session_list_search_moved_times },
  execute: { once: m.session_list_search_ran_once, times: m.session_list_search_ran_times },
};

/** What the session did with the target and how many times: "Read 2 times". */
export function sessionSearchUses({ action, uses }: SessionSearchUsed, locale: Locale): string {
  const words = USE_WORDS[action];
  return uses === 1
    ? words.once({}, { locale })
    : words.times({ count: uses.toLocaleString(locale) }, { locale });
}
