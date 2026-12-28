import { useState } from "react";

import {
  resolveEffectiveTopTab,
  sessionListActiveTopExcludedKeys,
  sessionListShowNeedsYouTab,
  type SessionListTopTab,
} from "../lib/session-list-needs-you";
import { SESSION_LIST_PINNED_FOLD_KEY } from "../lib/session-list-pinned";
import { sessionListShelfListsAlone } from "../lib/session-list-shelf";
import { useAlwaysOnShelfAgents } from "./use-always-on-shelf-agents";
import type { useSessionListComputers } from "./use-session-list-computers";
import type { SessionListViewModel } from "./use-session-list-view";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

/**
 * The list's top: whether a lone shelf (Pinned, Always-on) replaces the body, the Always-on
 * toggle's agents, and the Needs-you/Pinned tabs with the rows they take out of the body.
 */
export function useSessionListTopShelf(
  view: SessionListViewModel,
  multi: MultiComputerListState | null,
  pinnedRead: SessionListViewModel["pinned"]
) {
  const pinnedShelf = sessionListShelfListsAlone(view.shelf);
  const alwaysOnAgents = useAlwaysOnShelfAgents(view, multi);
  const [localTab, setLocalTab] = useState<SessionListTopTab>("needs_you");
  const { topTab = localTab, setTopTab = setLocalTab } = view;
  return {
    pinnedShelf,
    alwaysOnAgents,
    topTab,
    setTopTab,
    ...resolvePriorityTopTabState(view, pinnedRead, pinnedShelf, topTab),
  };
}

/** The top tabs' Needs-you read and the rows they take out of the body; no tab on a lone shelf. */
function resolvePriorityTopTabState(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  pinnedShelf: boolean,
  topTab: SessionListTopTab
) {
  const showNeedsYouTab = !pinnedShelf && sessionListShowNeedsYouTab(view.shelf, view.sort);
  const needsYouRead = showNeedsYouTab ? view.needsYou : undefined;
  const hasNeedsYou = Boolean(
    needsYouRead && !needsYouRead.loading && (needsYouRead.sessions.length > 0 || needsYouRead.more)
  );
  const hasPinned = Boolean(
    pinnedRead && !pinnedRead.loading && (pinnedRead.sessions.length > 0 || pinnedRead.more)
  );
  const effectiveTopTab = resolveEffectiveTopTab(topTab, hasNeedsYou, hasPinned);
  const excludedBodyRowKeys = sessionListActiveTopExcludedKeys({
    collapsed: view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY),
    activeTab: effectiveTopTab,
    needsYouSessions: needsYouRead?.sessions ?? [],
  });
  const prioritySessions =
    !pinnedShelf && view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY)
      ? []
      : ((effectiveTopTab === "needs_you" ? needsYouRead : pinnedRead)?.sessions ?? []);
  return { needsYouRead, excludedBodyRowKeys, prioritySessions };
}
