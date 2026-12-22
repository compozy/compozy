import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import type { TabStripColor } from "@compozy/ui";
import type { BrowserTab } from "../types";
import { browserPageTitle } from "./browser-address";

/** The group of the pages that the operator opened. It goes first and shows no label. */
export const OPERATOR_GROUP = "operator";

/** One page of a Browser, as the strip, All tabs and Start draw it. */
export interface BrowserPageTab {
  id: string;
  title: string;
  url: string;
  icon?: string;
  group: BrowserTab["group"];
  position: number;
  pinned: boolean;
  asleep: boolean;
  loading: boolean;
  /** An agent acts on the page now. */
  acting: boolean;
  /** The page waits for the operator, for example to sign in. */
  needsYou: boolean;
  sound?: "playing" | "muted";
  /** An agent asked to show this page and the operator has not looked at it. */
  unseen: boolean;
  canClose: boolean;
}

export interface BrowserTabSection<Tab extends BrowserPageTab = BrowserPageTab> {
  key: string;
  /** Empty for the operator's own pages. */
  label: string;
  /** Absent for the operator's own pages. */
  color?: TabStripColor;
  tabs: Tab[];
}

export interface BrowserTabLayout<Tab extends BrowserPageTab = BrowserPageTab> {
  /** Every tab in strip order: pinned, then each group. */
  order: Tab[];
  pinned: Tab[];
  /** The groups of the strip, without the pinned tabs. */
  strip: BrowserTabSection<Tab>[];
  /** The groups of a list. A pinned tab goes first in its own group. */
  lists: BrowserTabSection<Tab>[];
}

export function browserPageTab(
  tab: BrowserTab,
  { unseen = false, readOnly = false }: { unseen?: boolean; readOnly?: boolean } = {},
  locale: Locale = getLocale()
): BrowserPageTab {
  return {
    id: tab.tab_id,
    title: browserPageTitle(tab.title, tab.url, locale),
    url: tab.url,
    icon: tab.favicon_url,
    group: tab.group,
    position: tab.position,
    pinned: tab.pinned,
    asleep: tab.state === "dormant",
    loading: Boolean(tab.loading) || tab.state === "attaching" || tab.state === "switching",
    acting: Boolean(tab.use.acting?.length),
    needsYou: Boolean(tab.control.login_req_id),
    sound: tab.muted ? "muted" : tab.audible ? "playing" : undefined,
    unseen,
    canClose: !readOnly && (tab.viewer?.can_close ?? true),
  };
}

/** The name of a group. The operator's own group has none. */
export function browserGroupName(group: BrowserTab["group"], locale: Locale = getLocale()) {
  if (group.key === OPERATOR_GROUP) return "";
  return group.label || m.browser_deleted_session({}, { locale });
}

/** The name of a group in the focus order of the strip. */
export function browserGroupStop(key: string) {
  return "group:" + key;
}

function isColor(color: number): color is TabStripColor {
  return Number.isInteger(color) && color >= 1 && color <= 8;
}

function compareTabs(a: BrowserPageTab, b: BrowserPageTab) {
  return (
    Number(b.pinned) - Number(a.pinned) ||
    a.group.order - b.group.order ||
    a.position - b.position ||
    (a.id < b.id ? -1 : Number(a.id > b.id))
  );
}

function sections<Tab extends BrowserPageTab>(sorted: Tab[], locale: Locale) {
  const found = new Map<string, BrowserTabSection<Tab> & { order: number }>();
  for (const tab of sorted) {
    const { key, color, order } = tab.group;
    const section = found.get(key);
    if (section) {
      section.tabs.push(tab);
      continue;
    }
    const own = key === OPERATOR_GROUP;
    found.set(key, {
      key,
      label: browserGroupName(tab.group, locale),
      color: own ? undefined : isColor(color) ? color : 1,
      order: own ? -1 : order,
      tabs: [tab],
    });
  }
  return [...found.values()]
    .sort((a, b) => a.order - b.order)
    .map(({ key, label, color, tabs }): BrowserTabSection<Tab> => ({ key, label, color, tabs }));
}

/** Sorts by `pinned`, `group.order`, `position` and `tab_id`, and puts the tabs in their groups. */
export function browserTabLayout<Tab extends BrowserPageTab>(
  tabs: readonly Tab[],
  locale: Locale = getLocale()
): BrowserTabLayout<Tab> {
  const sorted = [...tabs].sort(compareTabs);
  const pinned = sorted.filter(tab => tab.pinned);
  const strip = sections(
    sorted.filter(tab => !tab.pinned),
    locale
  );
  return {
    order: [...pinned, ...strip.flatMap(section => section.tabs)],
    pinned,
    strip,
    lists: sections(sorted, locale),
  };
}

export type BrowserTabMark = "attention" | "running" | "unseen";

/** The one mark of a tab or a folded group: the operator's turn, then an agent's work, then news. */
export function browserTabMark(tabs: readonly BrowserPageTab[]): BrowserTabMark | undefined {
  if (tabs.some(tab => tab.needsYou)) return "attention";
  if (tabs.some(tab => tab.acting)) return "running";
  return tabs.some(tab => tab.unseen) ? "unseen" : undefined;
}

export function browserMarkText(mark: BrowserTabMark, locale: Locale = getLocale()) {
  if (mark === "attention") return m.browser_needs_you({}, { locale });
  if (mark === "running") return m.browser_in_use({}, { locale });
  return m.browser_not_viewed_yet({}, { locale });
}

export function browserTabCount(count: number, locale: Locale = getLocale()) {
  return count === 1
    ? m.browser_count_tab({ count }, { locale })
    : m.browser_count_tabs({ count }, { locale });
}

/** The accessible name of a tab: its title, its group and every state that it shows. */
export function browserTabSummary(
  tab: BrowserPageTab,
  group?: string,
  locale: Locale = getLocale()
) {
  return [
    tab.title,
    group && m.browser_opened_by_name({ name: group }, { locale }),
    tab.needsYou && m.browser_needs_you({}, { locale }),
    tab.acting && m.browser_in_use({}, { locale }),
    tab.loading && m.browser_loading_page({}, { locale }),
    tab.asleep && m.browser_asleep({}, { locale }),
    tab.sound === "playing" && m.browser_playing_sound({}, { locale }),
    tab.sound === "muted" && m.browser_muted({}, { locale }),
    tab.unseen && m.browser_not_viewed_yet({}, { locale }),
  ]
    .filter(Boolean)
    .join(", ");
}

/** The tab that gets the page area after a close: the next one that stays, then the previous one. */
export function browserTabAfterClose(
  order: readonly BrowserPageTab[],
  activeId: string | undefined,
  closed: readonly string[]
): string | undefined {
  if (activeId === undefined || !closed.includes(activeId)) return activeId;
  const gone = new Set(closed);
  const at = order.findIndex(tab => tab.id === activeId);
  if (at < 0) return undefined;
  const stays = (tab: BrowserPageTab) => !gone.has(tab.id);
  return (order.slice(at + 1).find(stays) ?? order.slice(0, at).filter(stays).at(-1))?.id;
}
