/** The desktop around the draft's windows: the production menu bar, rail and tab bar from props. */
import { Settings } from "@compozy/ui/icons";
import type { ReactNode } from "react";
import { ThemeToggle, cn } from "@compozy/ui";

import { DesktopIndicators } from "@/systems/os/components/desktop-indicators";
import { OsDock, OsRailButton } from "@/systems/os/components/os-dock";
import { OsDockTabBar } from "@/systems/os/components/os-dock-tab-bar";
import { OsMenuBar, type OsMenuBarProps } from "@/systems/os/components/os-menubar";
import type { OsDockItemData } from "@/systems/os/lib/os-dock-model";
import { OS_COMPACT_BREAKPOINT } from "@/systems/os/lib/os-types";
import { applyTheme } from "@/systems/theme/lib/apply-theme";

import { useMediaQuery } from "../always-on-agents-shared/hooks/use-media-query";
import { useCanvasTheme } from "../always-on-agents-shared/use-canvas-theme";
import { leaf, split, type DraftTab, type DraftWindow } from "../window-tabs-shared/model";
import { OsTabBar } from "../window-tabs-shared/os-tab-bar";
import { PROJECT } from "./model";

const DOCK = [
  { id: "dashboard", name: "Dashboard", icon: "dashboard" },
  { id: "session", name: "Sessions", icon: "sessions" },
  { id: "terminal", name: "Terminal", icon: "terminal" },
  { id: "browser", name: "Browser", icon: "browser" },
  { id: "agents", name: "Agents", icon: "agents" },
  { id: "files", name: "Files", icon: "files" },
  { id: "loops", name: "Loops", icon: "loops" },
  { id: "automations", name: "Automations", icon: "automations" },
  { id: "marketplace", name: "Marketplace", icon: "marketplace" },
  { id: "vault", name: "Vault", icon: "vault" },
] as const satisfies readonly OsDockItemData[];

const DESKTOPS = [
  { id: "control", name: "Control" },
  { id: "build", name: "Build" },
];

const ignore = () => undefined;

export interface ShellTab {
  id: string;
  /** The windows of the tab, the lead first. Two or more windows are a split. */
  windows: readonly DraftWindow[];
}

export interface ShellProps {
  app: "session" | "browser" | "settings";
  tabs: readonly ShellTab[];
  activeTabId: string;
  /** Pages of all the Browsers in the project, awake or asleep. */
  pageCount: number;
  /** Sign-in requests that wait for the operator. */
  signIns?: number;
  onSelectApp?: (id: string) => void;
  onSelectTab?: (id: string) => void;
  wrapBellTrigger?: OsMenuBarProps["wrapBellTrigger"];
  children: ReactNode;
}

function toDraftTab(tab: ShellTab): DraftTab {
  const leaves = tab.windows.map(window => leaf(window.id));
  return { id: tab.id, root: leaves.length > 1 ? split(tab.id, "row", leaves) : leaves[0]! };
}

function RailFoot({ active }: { active: boolean }) {
  const theme = useCanvasTheme();
  return (
    <>
      <ThemeToggle
        resolvedTheme={theme}
        onClick={() => applyTheme(theme === "dark" ? "light" : "dark")}
      />
      <OsRailButton label="Settings" className={cn(active && "bg-rail-selected text-fg")}>
        <Settings aria-hidden="true" className="size-4" />
      </OsRailButton>
    </>
  );
}

export function Shell({
  app,
  tabs,
  activeTabId,
  pageCount,
  signIns = 0,
  onSelectApp = ignore,
  onSelectTab,
  wrapBellTrigger,
  children,
}: ShellProps) {
  const compact = useMediaQuery(`(max-width: ${OS_COMPACT_BREAKPOINT - 0.02}px)`);
  const items: OsDockItemData[] = DOCK.map(item => ({
    ...item,
    active: item.id === app,
    running: item.id === "session" || item.id === app,
    ...(item.id === "browser" && pageCount > 0
      ? { badge: pageCount, pendingLogins: signIns }
      : undefined),
  }));
  const windows = Object.fromEntries(
    tabs.flatMap(tab => tab.windows.map(window => [window.id, window] as const))
  );
  const foot = <RailFoot active={app === "settings"} />;
  return (
    <div
      className={cn(
        "relative grid h-dvh w-full overflow-hidden bg-rail text-body text-fg",
        compact
          ? "grid-cols-[minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)_auto]"
          : "grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)]"
      )}
    >
      <OsMenuBar
        className="col-span-full"
        commandShortcutLabel="⌘K"
        menus={
          compact
            ? undefined
            : ["Session", "Go", "Window", "Help"].map(menu => (
                <span
                  key={menu}
                  className="flex h-8.5 items-center rounded-md px-2.5 text-body text-muted-foreground"
                >
                  {menu}
                </span>
              ))
        }
        notifications={signIns}
        pager={
          compact ? undefined : (
            <DesktopIndicators
              activeDesktopId="build"
              desktops={DESKTOPS}
              onCloseDesktop={ignore}
              onCreateDesktop={ignore}
              onOpenOverview={ignore}
              onRenameDesktop={ignore}
              onReorderDesktop={ignore}
              onSelectDesktop={ignore}
            />
          )
        }
        workspace={{ name: PROJECT }}
        wrapBellTrigger={wrapBellTrigger}
      />
      {compact ? null : (
        <OsDock className="row-span-2" foot={foot} items={items} onSelect={onSelectApp} />
      )}
      <OsTabBar
        compact={compact}
        tabs={tabs.map(toDraftTab)}
        windows={windows}
        activeTabId={activeTabId}
        onActivate={onSelectTab}
      />
      <div
        data-slot="os-desk"
        className={cn(
          "relative flex min-h-0 min-w-0 overflow-hidden border-t border-line bg-canvas",
          !compact && "rounded-tl-lg border-l"
        )}
      >
        {children}
      </div>
      {compact ? <OsDockTabBar items={items} onSelect={onSelectApp} trailing={foot} /> : null}
    </div>
  );
}
