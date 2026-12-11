import type { LaneTabsItem } from "@compozy/ui";
import { Activity, ImageIcon, LayoutDashboard, MessagesSquare, Users } from "@compozy/ui/icons";
import { createContext } from "react";

const viewIcons = new Map([
  ["overview", LayoutDashboard],
  ["messages", MessagesSquare],
  ["members", Users],
  ["activity", Activity],
  ["progress", ImageIcon],
]);

type View = LaneTabsItem<string>;

export const WorkViewsContext = createContext<readonly View[] | null>(null);

export const WorkProgressContext = createContext<"assignment" | "usage" | null>(null);

/** Match the published view IDs, independent of extension name, display text and badge values. */
export function workViews(tabs: readonly View[] | undefined) {
  return tabs && Array.from(viewIcons.keys()).every(id => tabs.some(tab => tab.value === id))
    ? tabs
    : null;
}

export function withViewIcon(tab: View): View {
  const ViewGlyph = viewIcons.get(tab.value);
  if (!ViewGlyph) return tab;
  return {
    ...tab,
    label: (
      <span data-work-view={tab.value} className="inline-flex items-center">
        <ViewGlyph
          aria-hidden="true"
          className="mr-1.5 hidden size-3.5 @min-[35rem]/work-panel:block"
        />
        {tab.label}
      </span>
    ),
  };
}
