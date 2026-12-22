import type { ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  ContextMenu,
  ContextMenuTrigger,
  TabStripGroup,
  TabStripGroupLabel,
  TabStripGroupName,
} from "@compozy/ui";
import {
  browserGroupStop,
  browserMarkText,
  browserTabCount,
  browserTabMark,
  type BrowserTabSection,
} from "../lib/browser-tab-groups";
import { BrowserTabMarkGlyph } from "./browser-tab-mark";

export interface BrowserTabGroupProps {
  section: BrowserTabSection;
  collapsed: boolean;
  /** `ContextMenuContent` for the group's name. */
  menu?: ReactNode;
  onToggle: (key: string) => void;
  /** The group's tabs. A collapsed group hides them. */
  children: ReactNode;
}

/** The pages of one agent, extension, app or Loop, on one tray in the group's color. */
export function BrowserTabGroup({
  section,
  collapsed,
  menu,
  onToggle,
  children,
}: BrowserTabGroupProps) {
  const locale = useLocale();

  const { key, label, color, tabs } = section;
  if (!color) return children;
  const count = browserTabCount(tabs.length, locale);
  const mark = collapsed ? browserTabMark(tabs) : undefined;
  const name = (
    <TabStripGroupName
      value={browserGroupStop(key)}
      name={label}
      label={[label, count, collapsed && browserMarkText(tabs, locale)].filter(Boolean).join(", ")}
      folded={collapsed}
      count={tabs.length}
      mark={mark && <BrowserTabMarkGlyph mark={mark} />}
      tooltip={
        <>
          <p className="truncate font-medium">{label}</p>
          <p className="text-micro text-muted-foreground">
            {count} ·{" "}
            {collapsed
              ? m.browser_click_to_expand({}, { locale })
              : m.browser_click_to_collapse({}, { locale })}
          </p>
        </>
      }
      onToggle={() => onToggle(key)}
    />
  );
  return (
    <TabStripGroup label={label + ", " + count} color={color}>
      {menu ? (
        <ContextMenu>
          <ContextMenuTrigger render={name} />
          {menu}
        </ContextMenu>
      ) : (
        name
      )}
      {collapsed ? null : children}
    </TabStripGroup>
  );
}

/** The name of a group in a list. The group's tint is the same as in the strip. */
export function BrowserGroupLabel({ section }: { section: BrowserTabSection }) {
  const locale = useLocale();

  if (!section.color) return m.browser_your_tabs({}, { locale });
  return <TabStripGroupLabel color={section.color}>{section.label}</TabStripGroupLabel>;
}
