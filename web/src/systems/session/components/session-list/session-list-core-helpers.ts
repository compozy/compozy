import { type Locale } from "@compozy/i18n";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import {
  sessionListAlwaysOnShelfCount,
  sessionListPinnedToggleCount,
} from "../../lib/session-list-pinned";
import { sessionListShelfListsAlone } from "../../lib/session-list-shelf";
import { buildSessionListThreads, countThreadSessions } from "../../lib/session-list-threads";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

/** Which computers the list shows, and where its toolbar creates. */
export function listComputerControls(
  multi: MultiComputerListState | null,
  view: SessionListViewModel
) {
  const multiComputerVisible = multi?.multiComputerVisible === true;
  const scopedRemoteSource = multi?.scopedRemoteSource ?? null;
  const computersLayout = multi?.computersLayout ?? "separate";
  return {
    multiComputerVisible,
    scopedRemoteSource,
    computersLayout,
    isRemoteOrMulti: multiComputerVisible || scopedRemoteSource !== null,
    toolbarComputer:
      scopedRemoteSource?.key ?? (multi?.isScopedToLocal ? LOCAL_COMPUTER_ID : undefined),
    computerLayoutOption:
      multiComputerVisible && view.setComputers
        ? { value: computersLayout, onValueChange: view.setComputers }
        : undefined,
  };
}

export function openToolbarSession(
  open: (options?: SessionCreateOpenOptions) => void,
  computerId: ComputerSessionsSource["key"] | undefined
) {
  if (computerId) open({ computerId });
  else open();
}

/** The header's count of what the list shows. */
export function sessionListVisibleCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  threads: ReturnType<typeof buildSessionListThreads>,
  filter: string,
  locale: Locale
): number | null {
  // The Pinned shelf counts pins, as its toggle does: a carried session lists under its pin. The
  // Always-on shelf counts each agent it lists, flat as it lists them (#2471).
  if (view.shelf === "always_on") return sessionListAlwaysOnShelfCount(pinnedRead);
  if (sessionListShelfListsAlone(view.shelf))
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
