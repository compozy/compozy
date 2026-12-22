import type { ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  Kbd,
  TabStrip,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  type TabStripStop,
} from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";
import { useStripDrag } from "../hooks/use-strip-drag";
import {
  browserGroupName,
  browserGroupStop,
  browserTabLayout,
  type BrowserPageTab,
  type BrowserTabSection,
} from "../lib/browser-tab-groups";
import { BrowserStripTab } from "./browser-strip-tab";
import { BrowserTabGroup } from "./browser-tab-group";

export interface BrowserTabStripProps {
  /** The tabs of this Browser, in any order. */
  tabs: readonly BrowserPageTab[];
  /** Absent while Start shows. */
  activeId?: string;
  /** The keys of the collapsed groups. */
  collapsed: ReadonlySet<string>;
  readOnly?: boolean;
  /** The keys of the New tab command, for its tooltip. */
  newTabKeys?: string;
  /** The All tabs button. */
  allTabs?: ReactNode;
  /** `ContextMenuContent` for a tab. */
  tabMenu?: (tab: BrowserPageTab) => ReactNode;
  /** `ContextMenuContent` for the name of a group. */
  groupMenu?: (section: BrowserTabSection) => ReactNode;
  onSelect: (id: string) => void;
  onClose: (ids: string[]) => void;
  onMute: (id: string, muted: boolean) => void;
  /**
   * `afterId` is the tab before the new place, or "" for the first place of the group. Absent
   * when tabs cannot move.
   */
  onMove?: (id: string, afterId: string) => Promise<unknown> | void;
  onToggleGroup: (key: string) => void;
  onNewTab: () => void;
  /** The focused tab closed and no tab is left. */
  onFocusAddress: () => void;
}

/** The pages of one Browser in the window head: pinned, the operator's own, then the groups. */
export function BrowserTabStrip({
  tabs,
  activeId,
  collapsed,
  readOnly = false,
  newTabKeys,
  allTabs,
  tabMenu,
  groupMenu,
  onSelect,
  onClose,
  onMute,
  onMove,
  onToggleGroup,
  onNewTab,
  onFocusAddress,
}: BrowserTabStripProps) {
  const locale = useLocale();

  const layout = browserTabLayout(tabs, locale);
  const drag = useStripDrag({ tabs: layout.order, onMove: readOnly ? undefined : onMove });
  const pinned = drag.arrange(layout.pinned);
  const sections = layout.strip.map(section => ({ ...section, tabs: drag.arrange(section.tabs) }));

  const stops: TabStripStop[] = pinned.map(tab => ({ value: tab.id }));
  let activeStop = activeId;
  for (const { key, color, tabs: members } of sections) {
    const folded = collapsed.has(key) && color !== undefined;
    if (color) stops.push({ value: browserGroupStop(key), group: folded ? "folded" : "open" });
    if (!folded) stops.push(...members.map(tab => ({ value: tab.id })));
    else if (members.some(tab => tab.id === activeId)) activeStop = browserGroupStop(key);
  }

  const render = (tab: BrowserPageTab) => (
    <BrowserStripTab
      key={tab.id}
      tab={tab}
      group={browserGroupName(tab.group, locale) || undefined}
      active={tab.id === activeId}
      dragging={tab.id === drag.draggingId}
      readOnly={readOnly}
      menu={tabMenu?.(tab)}
      onSelect={onSelect}
      onClose={onClose}
      onMute={onMute}
    />
  );
  return (
    <TabStrip
      label={m.browser_browser_tabs({}, { locale })}
      stops={stops}
      activeStop={activeStop}
      onEmptied={onFocusAddress}
      trail={allTabs}
      action={
        readOnly ? null : (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="quiet"
                  size="icon-sm"
                  aria-label={m.browser_new_tab({}, { locale })}
                  onClick={onNewTab}
                />
              }
            >
              <Plus aria-hidden="true" />
            </TooltipTrigger>
            <TooltipContent side="bottom">
              {m.browser_new_tab({}, { locale })}
              {newTabKeys ? <Kbd>{newTabKeys}</Kbd> : null}
            </TooltipContent>
          </Tooltip>
        )
      }
      {...drag.dragProps}
    >
      {pinned.map(render)}
      {sections.map(section => (
        <BrowserTabGroup
          key={section.key}
          section={section}
          collapsed={collapsed.has(section.key)}
          menu={section.color && groupMenu?.(section)}
          onToggle={onToggleGroup}
        >
          {section.tabs.map(render)}
        </BrowserTabGroup>
      ))}
    </TabStrip>
  );
}
