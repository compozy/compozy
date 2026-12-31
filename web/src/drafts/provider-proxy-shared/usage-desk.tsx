/** The desk of every screen: the production menu bar with the Usage item, and one open tab. */
import { useState } from "react";

import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@compozy/ui";

import { useMediaQuery } from "@/hooks/use-media-query";

import { TAB, WINDOWS } from "../window-tabs-shared/fixtures";
import { leadWindowId, leaf, type DraftTab, type DraftWindow } from "../window-tabs-shared/model";
import { OsTabBar } from "../window-tabs-shared/os-tab-bar";
import { WindowShell } from "../window-tabs-shared/shell";
import { WindowBody } from "../window-tabs-shared/window-bodies";
import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import { UsagePanel } from "./usage-panel";
import { UsageTrayMeter } from "./usage-tray-meter";

const USAGE_TAB: DraftTab = { id: "t-usage", root: leaf("usage") };
const DESK_WINDOWS: Record<string, DraftWindow> = {
  ...WINDOWS,
  usage: { id: "usage", app: "usage", title: "Usage" },
};

export interface UsageDeskProps {
  model: UsageAccountsModel;
  /** What the state shows: the menu bar item, its popover, or the Usage window. */
  surface: "menu-bar" | "popover" | "window";
}

export function UsageDesk({ model, surface }: UsageDeskProps) {
  const compact = useMediaQuery("(max-width: 959px)");
  const [open, setOpen] = useState(surface === "popover");
  const [activeTab, setActiveTab] = useState(surface === "window" ? USAGE_TAB.id : TAB.auth.id);
  const [usageOpen, setUsageOpen] = useState(surface === "window");
  const tabs = usageOpen ? [TAB.dash, TAB.auth, USAGE_TAB] : [TAB.dash, TAB.auth, TAB.review];
  const onUsage = activeTab === USAGE_TAB.id;
  const activeWindow = leadWindowId(tabs.find(tab => tab.id === activeTab) ?? TAB.auth);
  return (
    <WindowShell
      bar={
        <OsTabBar
          activeTabId={activeTab}
          onActivate={setActiveTab}
          tabs={tabs}
          windows={DESK_WINDOWS}
        />
      }
      compact={compact}
      usageControl={trayClassName =>
        // With Usage off, or nothing loaded, the menu bar has no Usage item.
        model.empty ? null : (
          <Popover onOpenChange={setOpen} open={open}>
            <PopoverTrigger
              render={
                <UsageTrayMeter
                  className={trayClassName}
                  explain={surface === "menu-bar"}
                  model={model}
                  panelOpen={open}
                />
              }
            />
            <PopoverContent
              align="end"
              className="max-h-[min(42rem,calc(100dvh-4rem))] w-110 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
            >
              <UsagePanel
                className="flex-1"
                model={model}
                onOpenUsage={() => {
                  setOpen(false);
                  setUsageOpen(true);
                  setActiveTab(USAGE_TAB.id);
                }}
                title={<PopoverTitle>Usage</PopoverTitle>}
              />
            </PopoverContent>
          </Popover>
        )
      }
    >
      {onUsage ? (
        <UsagePanel
          className="mx-auto w-full max-w-352 flex-1"
          model={model}
          title={<h1 className="text-item-title font-medium text-fg-strong">Usage</h1>}
          wide
        />
      ) : (
        <WindowBody window={DESK_WINDOWS[activeWindow]!} />
      )}
    </WindowShell>
  );
}
