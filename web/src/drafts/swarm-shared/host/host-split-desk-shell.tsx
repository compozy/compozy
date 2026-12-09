/**
 * Multi-window split desktop shell for host states that show two windows side by side
 * on `os-desk` (`narrow`, `drawer`, `two-windows`). Uses the real `OsMenuBar`, `OsDock`,
 * `DesktopIndicators`, `OsWindowSurface`, and `@compozy/ui` `ResizablePanelGroup` without
 * nesting window heads.
 * - Below 640 px shell width: hides app menus so the workspace chip stays clean on one line.
 * - Below 900 px desk width: collapses the split to the focused window full width.
 */
import { Settings } from "@compozy/ui/icons";
import { useRef, type ReactNode } from "react";

import {
  Icon,
  Pill,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  ThemeToggle,
  cn,
} from "@compozy/ui";

import { DesktopIndicators } from "@/systems/os/components/desktop-indicators";
import { OsDock, OsRailButton } from "@/systems/os/components/os-dock";
import { OsMenuBar } from "@/systems/os/components/os-menubar";
import type { OsDockItemData } from "@/systems/os/lib/os-dock-model";
import { applyTheme } from "@/systems/theme/lib/apply-theme";

import type { DraftTab } from "../../always-on-agents-shared/draft-shell";
import { useCanvasTheme } from "../../always-on-agents-shared/use-canvas-theme";
import { useWindowWidth } from "./hooks/use-window-width";
import { COMPACT_MENUBAR_CLASS } from "./host-window-constants";

const DOCK = [
  { id: "dashboard", name: "Dashboard", icon: "dashboard" },
  { id: "sessions", name: "Sessions", icon: "sessions" },
  { id: "terminal", name: "Terminal", icon: "terminal" },
  { id: "agents", name: "Agents", icon: "agents" },
  { id: "loops", name: "Loops", icon: "loops" },
  { id: "automations", name: "Automations", icon: "automations" },
  { id: "marketplace", name: "Marketplace", icon: "marketplace" },
  { id: "vault", name: "Vault", icon: "vault" },
] as const;

const DESKTOPS = [
  { id: "control", name: "Control" },
  { id: "build", name: "Build" },
  { id: "review", name: "Review" },
];

const MENUS = ["Session", "Go", "Window", "Help"];
const SHELL_COMPACT_MENUBAR_PX = 640;
const DESK_SPLIT_MIN_WIDTH_PX = 900;

function dockItems(sessionBadge: number): OsDockItemData[] {
  return DOCK.map(item => ({
    ...item,
    running: item.id === "sessions" || item.id === "terminal",
    active: item.id === "sessions",
    badge: item.id === "sessions" && sessionBadge > 0 ? sessionBadge : undefined,
  }));
}

function SplitRailFoot() {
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

export interface HostSplitDeskShellProps {
  scope?: string;
  sessionBadge?: number;
  notifications?: number;
  tabs?: readonly DraftTab[];
  activeTabId?: string;
  leftFlex?: number;
  rightFlex?: number;
  /** Fixed pixel default width for the right window (keeps narrow-by-design states narrow at wide viewports). */
  rightDefaultSizePx?: number;
  /** Maximum pixel width for the right window (e.g. keeps `drawer` below 900 px at 2084 px). */
  rightMaxSizePx?: number;
  /** Which side stays mounted full width when the desk is narrower than 900 px. */
  focusedSide?: "left" | "right";
  leftWindow: ReactNode;
  rightWindow: ReactNode;
}

export function HostSplitDeskShell({
  scope = "compozy",
  sessionBadge = 0,
  notifications = 0,
  tabs = [],
  activeTabId,
  leftFlex = 1,
  rightFlex = 1,
  rightDefaultSizePx,
  rightMaxSizePx,
  focusedSide = "right",
  leftWindow,
  rightWindow,
}: HostSplitDeskShellProps) {
  const shellRef = useRef<HTMLDivElement>(null);
  const deskRef = useRef<HTMLDivElement>(null);
  const shellWidth = useWindowWidth(shellRef);
  const deskWidth = useWindowWidth(deskRef);

  const compactMenubar = shellWidth !== null && shellWidth < SHELL_COMPACT_MENUBAR_PX;
  const collapseSplit = deskWidth !== null && deskWidth < DESK_SPLIT_MIN_WIDTH_PX;
  const total = leftFlex + rightFlex;
  const leftPercent = `${Math.round((leftFlex / total) * 100)}%`;
  const rightPercent = `${Math.round((rightFlex / total) * 100)}%`;
  const usesPixelRight = rightDefaultSizePx !== undefined;

  return (
    <div
      className={cn(
        "relative grid h-dvh w-full grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)] overflow-hidden bg-rail text-fg",
        compactMenubar && COMPACT_MENUBAR_CLASS
      )}
      ref={shellRef}
    >
      <OsMenuBar
        className="col-span-full"
        commandShortcutLabel="⌘K"
        menus={
          compactMenubar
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
        notifications={notifications}
        pager={
          <DesktopIndicators
            activeDesktopId="build"
            desktops={DESKTOPS}
            onCloseDesktop={() => undefined}
            onCreateDesktop={() => undefined}
            onOpenOverview={() => undefined}
            onRenameDesktop={() => undefined}
            onReorderDesktop={() => undefined}
            onSelectDesktop={() => undefined}
          />
        }
        workspace={{ name: scope }}
      />
      <OsDock
        className="col-start-1 row-span-2 row-start-2"
        foot={<SplitRailFoot />}
        items={dockItems(sessionBadge)}
        onSelect={() => undefined}
      />
      <div className="col-start-2 row-start-2 min-w-0">
        {tabs.length > 0 ? (
          <div
            className="flex h-10 min-w-0 items-center gap-1 bg-rail pr-2 pl-1.5"
            data-slot="os-tab-bar"
          >
            <div
              aria-label="Tabs"
              className="flex min-w-0 flex-1 items-center gap-1"
              role="tablist"
            >
              {tabs.map(tab => (
                <div
                  aria-selected={tab.id === (activeTabId ?? tabs[0]!.id)}
                  className={cn(
                    "flex h-6.75 max-w-64 min-w-10 flex-[1_1_14rem] items-center gap-2 rounded-sm px-2 text-body font-medium",
                    tab.id === (activeTabId ?? tabs[0]!.id)
                      ? "bg-fg/7 text-fg"
                      : "bg-fg/4 text-fg-2"
                  )}
                  key={tab.id}
                  role="tab"
                >
                  {tab.glyph}
                  <span className="min-w-0 flex-1 truncate">{tab.title}</span>
                  <Pill.Count count={tab.pending ?? 0} />
                </div>
              ))}
            </div>
          </div>
        ) : (
          <div className="h-10 bg-rail" />
        )}
      </div>
      <div
        className="relative col-start-2 row-start-3 flex min-h-0 min-w-0 overflow-hidden rounded-tl-lg border-t border-l border-line bg-canvas"
        data-slot="os-desk"
        ref={deskRef}
      >
        {collapseSplit ? (
          <div className="flex h-full min-h-0 min-w-0 flex-1 overflow-hidden">
            {focusedSide === "left" ? leftWindow : rightWindow}
          </div>
        ) : (
          <ResizablePanelGroup className="min-h-0 min-w-0 flex-1" orientation="horizontal">
            <ResizablePanel
              defaultSize={usesPixelRight ? undefined : leftPercent}
              id="host-split-left"
              minSize="25%"
              style={{ overflow: "hidden" }}
            >
              <div className="flex h-full min-h-0 min-w-0 overflow-hidden">{leftWindow}</div>
            </ResizablePanel>
            <ResizableHandle aria-label="Resize windows" />
            <ResizablePanel
              defaultSize={usesPixelRight ? rightDefaultSizePx : rightPercent}
              id="host-split-right"
              maxSize={rightMaxSizePx}
              minSize="25%"
              style={{ overflow: "hidden" }}
            >
              <div className="flex h-full min-h-0 min-w-0 overflow-hidden">{rightWindow}</div>
            </ResizablePanel>
          </ResizablePanelGroup>
        )}
      </div>
    </div>
  );
}
