import { useSyncExternalStore } from "react";
import { useTopbarSlot, type TopbarSlotStore } from "@compozy/ui";

import { useBrowserStrip } from "../hooks/use-browser-strip";
import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { BrowserAllTabs } from "./browser-all-tabs";
import { BrowserGroupMenuContent, BrowserTabMenuContent } from "./browser-tab-menu";
import { BrowserTabStrip } from "./browser-tab-strip";

/**
 * Publishes the head of a Browser window: what the view below it shows there, and the strip. It is
 * a leaf, so a change of the head does not render the view again.
 */
export function BrowserWindowHead({
  app,
  view,
  onEmptied,
}: {
  app: BrowserWindowOptions;
  view: TopbarSlotStore;
  onEmptied: () => void;
}) {
  const slot = useSyncExternalStore(view.subscribe, view.getSnapshot, view.getSnapshot);
  const strip = useBrowserStrip(app);
  const activeId = app.mode === "tab" ? app.tabId : undefined;
  const { tabs, closed, readOnly, tabMenu, groupMenu } = strip;
  useTopbarSlot({
    ...slot,
    tabLabel: app.windowTitle,
    context: (
      <BrowserTabStrip
        tabs={tabs}
        activeId={activeId}
        collapsed={strip.collapsed}
        readOnly={readOnly}
        newTabKeys={app.shortcuts?.newTab}
        tabMenu={tab => {
          const menu = tabMenu(tab);
          return menu && <BrowserTabMenuContent {...menu} />;
        }}
        groupMenu={section => <BrowserGroupMenuContent {...groupMenu(section)} />}
        onSelect={strip.select}
        onClose={strip.close}
        onMute={strip.mute}
        onMove={strip.move}
        onToggleGroup={strip.toggleGroup}
        onNewTab={() => app.onNewTab?.()}
        onFocusAddress={onEmptied}
        allTabs={
          <BrowserAllTabs
            tabs={tabs}
            closed={closed}
            activeId={activeId}
            readOnly={readOnly}
            onSelect={strip.select}
            onClose={strip.close}
            onReopen={strip.reopen}
          />
        }
      />
    ),
  });
  return null;
}
