import type { Locale } from "@compozy/i18n";

import type { SessionListViewModel } from "../hooks/use-session-list-view";
import { sessionListPinnedToggleCount } from "./session-list-pinned";
import { countThreadSessions, type buildSessionListThreads } from "./session-list-threads";

/** The sessions the header counts, or `null` where a count would name what a search hides. */
export function sessionListVisibleCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  threads: ReturnType<typeof buildSessionListThreads>,
  filter: string,
  locale: Locale
): number | null {
  // The Pinned shelf counts pins, as its toggle does: a carried session lists under its pin.
  if (view.shelf === "pinned")
    return sessionListPinnedToggleCount(pinnedRead, false, locale) ?? null;
  const pinned = pinnedRead?.sessions.length ?? 0;
  if (view.groupBy === "none") {
    return countThreadSessions(threads) - contextRowCount(view, threads) + pinned;
  }
  if (filter) return null;
  return view.groups.reduce((sum, group) => sum + group.total, pinned);
}

/** Context rows only hold the list's rows: the archive and a filtered list leave them uncounted. */
function contextRowCount(
  view: SessionListViewModel,
  threads: ReturnType<typeof buildSessionListThreads>
): number {
  if (view.shelf !== "archive" && !view.filtering) return 0;
  let count = 0;
  for (const thread of threads) {
    for (const row of [thread.session, ...thread.childSessions]) if (row.listContext) count += 1;
  }
  return count;
}
