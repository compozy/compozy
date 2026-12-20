import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import type {
  WindowManagerLayoutNode,
  WindowManagerLayoutPreview,
} from "./window-manager-layout-types";

type CountMessage = typeof m.settings_layout_change_desktop_one;
type CountedNoun = readonly [one: CountMessage, many: CountMessage];

const DESKTOP: CountedNoun = [
  m.settings_layout_change_desktop_one,
  m.settings_layout_change_desktop_many,
];
const TAB: CountedNoun = [m.settings_layout_change_tab_one, m.settings_layout_change_tab_many];
const SPLIT: CountedNoun = [
  m.settings_layout_change_split_one,
  m.settings_layout_change_split_many,
];
const WINDOW: CountedNoun = [
  m.settings_layout_change_window_one,
  m.settings_layout_change_window_many,
];

function counted(count: number, [one, many]: CountedNoun, locale: Locale): string | null {
  if (count === 0) return null;
  return (count === 1 ? one : many)({ count: count.toLocaleString(locale) }, { locale });
}

function collectSplitIds(node: WindowManagerLayoutNode, into: Set<string>): void {
  if (node.kind !== "split") return;
  into.add(node.id);
  for (const child of node.children) collectSplitIds(child, into);
}

/**
 * The daemon reports every changed tree node, leaves included; a leaf is a
 * window slot, already counted as a window. Only split nodes of the layout that
 * would apply count as splits.
 */
function changedSplitCount(preview: WindowManagerLayoutPreview): number {
  const splitIds = new Set<string>();
  for (const desktop of preview.document.desktops) {
    for (const tab of desktop.tabs) collectSplitIds(tab.root, splitIds);
  }
  return preview.changes.nodeIds.filter(id => splitIds.has(id)).length;
}

/** "changes 1 desktop, 5 tabs, 2 splits, 6 windows" in the product's nouns; zero counts are left out. */
export function layoutChangeSummary(
  preview: WindowManagerLayoutPreview,
  locale: Locale = getLocale()
): string {
  const { changes } = preview;
  const parts = [
    counted(changes.desktopIds.length, DESKTOP, locale),
    counted(changes.tabIds.length, TAB, locale),
    counted(changedSplitCount(preview), SPLIT, locale),
    counted(changes.windowIds.length, WINDOW, locale),
  ].filter((part): part is string => part !== null);
  return parts.length === 0
    ? m.settings_layout_nothing_changes({}, { locale })
    : m.settings_layout_changes_value({ value: String(parts.join(", ")) }, { locale });
}
