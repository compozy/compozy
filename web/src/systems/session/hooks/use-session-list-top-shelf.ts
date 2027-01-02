import { useState } from "react";

import {
  resolveEffectiveTopTab,
  readHasVisibleRows,
  sessionListActiveTopExcludedKeys,
  sessionListShowNeedsYouTab,
  type SessionListTopTab,
} from "../lib/session-list-needs-you";
import { SESSION_LIST_PINNED_FOLD_KEY } from "../lib/session-list-pinned";
import { useAlwaysOnShelfAgents } from "./use-always-on-shelf-agents";
import type { useSessionListComputers } from "./use-session-list-computers";
import type { SessionListViewModel } from "./use-session-list-view";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

/** The list's top: the Always-on toggle's agents, and the Needs-you/Pinned tabs with their rows. */
export function useSessionListTopShelf(
  view: SessionListViewModel,
  multi: MultiComputerListState | null,
  pinnedRead: SessionListViewModel["pinned"]
) {
  const alwaysOnAgents = useAlwaysOnShelfAgents(view, multi);
  const [localTab, setLocalTab] = useState<SessionListTopTab>("needs_you");
  const { topTab = localTab, setTopTab = setLocalTab } = view;
  return {
    alwaysOnAgents,
    topTab,
    setTopTab,
    ...resolvePriorityTopTabState(view, pinnedRead, topTab),
  };
}

/**
 * The top tabs' Needs-you read and the rows they take out of the body. BR-9: the tabs exist only
 * on the active shelf; a pin read kept elsewhere for the toolbar count renders and selects nothing.
 */
function resolvePriorityTopTabState(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  topTab: SessionListTopTab
) {
  if (view.shelf !== "active") {
    return { needsYouRead: undefined, excludedBodyRowKeys: null, prioritySessions: [] };
  }
  const showNeedsYouTab = sessionListShowNeedsYouTab(view.shelf, view.sort);
  const needsYouRead = showNeedsYouTab ? view.needsYou : undefined;
  const hasNeedsYou = readHasVisibleRows(needsYouRead);
  const hasPinned = readHasVisibleRows(pinnedRead);
  const effectiveTopTab = resolveEffectiveTopTab(topTab, hasNeedsYou, hasPinned);
  const collapsed = view.collapsedGroupKeys.has(SESSION_LIST_PINNED_FOLD_KEY);
  const excludedBodyRowKeys = sessionListActiveTopExcludedKeys({
    collapsed,
    activeTab: effectiveTopTab,
    needsYouSessions: needsYouRead?.sessions ?? [],
  });
  const prioritySessions = collapsed
    ? []
    : ((effectiveTopTab === "needs_you" ? needsYouRead : pinnedRead)?.sessions ?? []);
  return { needsYouRead, excludedBodyRowKeys, prioritySessions };
}
