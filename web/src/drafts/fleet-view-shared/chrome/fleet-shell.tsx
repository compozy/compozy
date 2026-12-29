/**
 * The real app shell around the map: menubar, pager, dock and tabs from the production parts.
 * Below the compact breakpoint the dock moves to the bottom, as in production.
 */
import { Settings } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Icon, ThemeToggle, cn } from "@compozy/ui";

import { DesktopIndicators } from "@/systems/os/components/desktop-indicators";
import { OsDock, OsRailButton } from "@/systems/os/components/os-dock";
import { OsDockTabBar } from "@/systems/os/components/os-dock-tab-bar";
import { OsMenuBar } from "@/systems/os/components/os-menubar";
import type { OsDockItemData } from "@/systems/os/lib/os-dock-model";
import { OS_COMPACT_BREAKPOINT } from "@/systems/os/lib/os-types";
import { applyTheme } from "@/systems/theme/lib/apply-theme";

import { useMediaQuery } from "../../always-on-agents-shared/hooks/use-media-query";
import { useCanvasTheme } from "../../always-on-agents-shared/use-canvas-theme";
import { leaf, split, type DraftTab, type DraftWindow } from "../../window-tabs-shared/model";
import { OsTabBar } from "../../window-tabs-shared/os-tab-bar";
import { AgentTileMark } from "./agent-tile-mark";
import { usePhone } from "./hooks/use-phone";

const COMPACT = `(max-width: ${OS_COMPACT_BREAKPOINT - 0.02}px)`;

const MENUS = ["Session", "Go", "Window", "Help"];

const DESKTOPS = [
  { id: "control", name: "Control" },
  { id: "build", name: "Build" },
  { id: "review", name: "Review" },
];

const DOCK = [
  { id: "dashboard", name: "Dashboard", icon: "dashboard" },
  { id: "sessions", name: "Sessions", icon: "sessions" },
  { id: "terminal", name: "Terminal", icon: "terminal" },
  { id: "files", name: "Files", icon: "files" },
  { id: "agents", name: "Agents", icon: "agents" },
  { id: "loops", name: "Loops", icon: "loops" },
  { id: "automations", name: "Automations", icon: "automations" },
  { id: "marketplace", name: "Marketplace", icon: "marketplace" },
  { id: "vault", name: "Vault", icon: "vault" },
] as const;

const WINDOWS: Record<string, DraftWindow> = {
  release: {
    id: "release",
    app: "session",
    title: "Release watch",
    mark: <AgentTileMark name="Release watch" />,
  },
  notes: { id: "notes", app: "session", title: "Release notes v0.8.21", provider: "gemini" },
  terminal: { id: "terminal", app: "terminal", title: "make dev" },
  map: { id: "map", app: "session", title: "Computers" },
};

const TABS: readonly DraftTab[] = [
  { id: "t-release", root: leaf("release") },
  { id: "t-notes", root: leaf("notes") },
  { id: "t-terminal", root: leaf("terminal") },
  { id: "t-map", root: leaf("map") },
];
const SPLIT_TABS: readonly DraftTab[] = [
  { id: "t-notes", root: leaf("notes") },
  { id: "t-map", root: split("s-map", "row", [leaf("release"), leaf("map")]) },
];
const PHONE_TABS = TABS.slice(-1);

function RailFoot() {
  const theme = useCanvasTheme();
  return (
    <>
      <ThemeToggle
        onClick={() => applyTheme(theme === "dark" ? "light" : "dark")}
        resolvedTheme={theme}
      />
      <OsRailButton label="Settings">
        <Icon as={Settings} className="size-4" />
      </OsRailButton>
    </>
  );
}

function dockItems(needsYou: number): OsDockItemData[] {
  return DOCK.map(item => ({
    ...item,
    running: item.id === "sessions" || item.id === "terminal",
    active: item.id === "sessions",
    badge: item.id === "sessions" && needsYou > 0 ? needsYou : undefined,
  }));
}

export interface FleetShellProps {
  needsYou: number;
  /** The map shares its tab with another window. */
  splitTab?: boolean;
  children: ReactNode;
}

export function FleetShell({ needsYou, splitTab = false, children }: FleetShellProps) {
  const compact = useMediaQuery(COMPACT);
  const phone = usePhone();
  const tabs = phone ? PHONE_TABS : splitTab ? SPLIT_TABS : TABS;
  const items = dockItems(needsYou);
  return (
    <div
      className={cn(
        "relative grid h-dvh w-full overflow-hidden bg-rail text-fg",
        compact
          ? "grid-cols-[minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)_auto]"
          : "grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)]"
      )}
      data-layout={compact ? "compact" : "desktop"}
    >
      <OsMenuBar
        className="col-span-full"
        commandShortcutLabel="⌘K"
        menus={
          compact
            ? undefined
            : MENUS.map(menu => (
                <span
                  className="flex h-8.5 items-center rounded-md px-2.5 text-body text-muted-foreground"
                  key={menu}
                >
                  {menu}
                </span>
              ))
        }
        notifications={needsYou}
        pager={
          phone ? undefined : (
            <DesktopIndicators
              activeDesktopId="control"
              desktops={DESKTOPS}
              onCloseDesktop={() => undefined}
              onCreateDesktop={() => undefined}
              onOpenOverview={() => undefined}
              onRenameDesktop={() => undefined}
              onReorderDesktop={() => undefined}
              onSelectDesktop={() => undefined}
            />
          )
        }
        workspace={{ name: "All projects" }}
      />
      {compact ? null : (
        <OsDock
          className="col-start-1 row-span-2 row-start-2"
          foot={<RailFoot />}
          items={items}
          onSelect={() => undefined}
        />
      )}
      <OsTabBar
        activeTabId="t-map"
        className={cn("row-start-2 min-w-0", compact ? "col-span-full" : "col-start-2")}
        compact={compact}
        tabs={tabs}
        windows={WINDOWS}
      />
      <div
        className={cn(
          "relative row-start-3 flex min-h-0 overflow-hidden border-t border-line",
          compact ? "col-span-full" : "col-start-2 rounded-tl-lg border-l"
        )}
        data-slot="os-desk"
      >
        {children}
      </div>
      {compact ? (
        <OsDockTabBar
          className="col-span-full row-start-4"
          items={items}
          onSelect={() => undefined}
          trailing={<RailFoot />}
        />
      ) : null}
    </div>
  );
}
