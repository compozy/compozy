import type { BrowserTab } from "../types";
import { browserPageNeed } from "./browser-page-need";

/** The group of the pages that the operator opened. It goes first and shows no label. */
export const OPERATOR_GROUP = "operator";

/** What the place of a page in the strip depends on. */
export interface BrowserTabPlace {
  id: string;
  pinned: boolean;
  group: BrowserTab["group"];
  position: number;
}

/** The operator's own group goes first, also when a daemon gives another group the same order. */
export function browserGroupRank({ key, order }: BrowserTabPlace["group"]) {
  return key === OPERATOR_GROUP ? -1 : order;
}

/** Strip order: pinned tabs, then each group, then the place in the group. */
export function compareTabPlaces(a: BrowserTabPlace, b: BrowserTabPlace) {
  return (
    Number(b.pinned) - Number(a.pinned) ||
    browserGroupRank(a.group) - browserGroupRank(b.group) ||
    a.position - b.position ||
    (a.id < b.id ? -1 : Number(a.id > b.id))
  );
}

/** The tabs of a Browser in strip order. */
export function orderBrowserTabs(tabs: readonly BrowserTab[]): BrowserTab[] {
  return tabs
    .map(tab => ({ ...tab, id: tab.tab_id, tab }))
    .sort(compareTabPlaces)
    .map(({ tab }) => tab);
}

/** A popup can share its opener's driver. Close children first, even after a drag in the strip. */
export function windowCloseOrder(ordered: readonly BrowserTab[]) {
  const children = new Map<string, BrowserTab[]>();
  for (const tab of ordered) {
    if (!tab.opener_tab_id) continue;
    const siblings = children.get(tab.opener_tab_id) ?? [];
    siblings.push(tab);
    children.set(tab.opener_tab_id, siblings);
  }
  const result: BrowserTab[] = [];
  const seen = new Set<string>();
  function visit(tab: BrowserTab) {
    if (seen.has(tab.tab_id)) return;
    seen.add(tab.tab_id);
    children.get(tab.tab_id)?.forEach(visit);
    result.push(tab);
  }
  ordered.forEach(visit);
  return result;
}

/** The page to show when `closing` leave the strip: the next one, else the previous one. */
export function nextBrowserTab(
  ordered: readonly string[],
  closing: readonly string[],
  activeId: string
): string | undefined {
  const at = ordered.indexOf(activeId);
  const stays = (id: string) => !closing.includes(id);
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
    tabs.find(browserPageNeed) ??
    tabs.find(tab => tab.tab_id === lastSeen) ??
    [...tabs].sort((a, b) => activity(b) - activity(a))[0]
  );
}
