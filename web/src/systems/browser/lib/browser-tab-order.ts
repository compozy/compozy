import type { BrowserTab } from "../types";

/** Strip order: pinned tabs, then each group, then the place in the group, then the tab ID. */
export function orderBrowserTabs(tabs: readonly BrowserTab[]): BrowserTab[] {
  return [...tabs].sort(
    (a, b) =>
      Number(b.pinned) - Number(a.pinned) ||
      a.group.order - b.group.order ||
      a.position - b.position ||
      (a.tab_id < b.tab_id ? -1 : Number(a.tab_id > b.tab_id))
  );
}

/** The page to show when `closing` leave the strip: the next one, else the previous one. */
export function nextBrowserTab(
  ordered: readonly BrowserTab[],
  closing: readonly string[],
  activeId: string
): BrowserTab | undefined {
  const at = ordered.findIndex(tab => tab.tab_id === activeId);
  const stays = (tab: BrowserTab) => !closing.includes(tab.tab_id);
  return (
    ordered.slice(at + 1).find(stays) ?? ordered.slice(0, Math.max(at, 0)).filter(stays).at(-1)
  );
}

/** The page a Browser opens on: one that needs the operator, the one seen last, the newest. */
export function browserLandingTab(
  tabs: readonly BrowserTab[],
  lastSeen: string | undefined
): BrowserTab | undefined {
  const activity = (tab: BrowserTab) => Date.parse(tab.last_activity_at ?? "") || 0;
  return (
    tabs.find(tab => tab.control.login_req_id) ??
    tabs.find(tab => tab.tab_id === lastSeen) ??
    [...tabs].sort((a, b) => activity(b) - activity(a))[0]
  );
}
