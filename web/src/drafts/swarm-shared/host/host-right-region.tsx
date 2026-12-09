/**
 * Generic session right-region frame (`_uiux.md` §S2, US-019, ADR-011).
 * Chooses drawer vs docked form strictly from the measured width of its session window
 * (`ResizeObserver`, never the viewport):
 * - Below 900 px window width (or if available region width cannot fit the 420 px docked
 *   minimum beside the transcript), renders `ResizableDrawer` overlay scoped inside the
 *   window via `OverlayContainerContext` + `contain-paint`.
 * - At 900 px and above, renders inline `ResizablePanelGroup` (default 45%, min 420 px,
 *   max 75%, handle named "Resize {panelTitle} panel") with optional side-chat drawer.
 */
import { useRef, useState, type ReactNode } from "react";

import {
  OverlayContainerContext,
  ResizableDrawer,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  type Layout,
} from "@compozy/ui";

import type { PanelSizePreset } from "../right-region";
import { useWindowWidth } from "./hooks/use-window-width";

export interface HostRightRegionProps {
  panelTitle: string;
  panelOpen: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  panelSize?: PanelSizePreset;
  /** Controlled docked width percentage for synced multi-window states (`two-windows`). */
  syncedSizePercent?: number;
  /** Revision incremented when another window resizes its docked panel. */
  syncedSizeRevision?: number;
  onDockedSizeChange?: (percent: number) => void;
  /** Controlled drawer width in pixels for synced narrow windows (`two-windows`, `drawer`). */
  drawerWidth?: number;
  onDrawerWidthChange?: (width: number) => void;
  minSizePx?: number;
  maxSize?: string;
  /** Measured width of the enclosing session window (falls back to own host container). */
  windowWidth?: number | null;
  /** Optional window-level overlay host so drawers cover the full window when a rail exists. */
  overlayContainer?: HTMLDivElement | null;
  /** Optional side-chat drawer rendered beside the inline panel (`with-side-chat`). */
  sideDrawer?: ReactNode;
  /** Reserve extra width when an open side-chat drawer sits beside the docked split. */
  sideDrawerWidthPx?: number;
  panel: ReactNode;
  children: ReactNode;
}

const MAIN_ID = "host-session-main";
const RIGHT_ID = "host-session-right-panel";
const DRAWER_BREAKPOINT_PX = 900;
const MIN_TRANSCRIPT_BESIDE_DOCKED_PX = 180;
const DEFAULT_DRAWER_WIDTH = 500;

function resolveSize(size: PanelSizePreset | undefined, minSizePx: number): string | number {
  if (size === undefined || size === "default") return "45%";
  if (size === "min") return minSizePx;
  if (size === "max") return "75%";
  return size;
}

export function HostRightRegion({
  panelTitle,
  panelOpen,
  onPanelOpenChange,
  panelSize = "default",
  syncedSizePercent,
  syncedSizeRevision = 0,
  onDockedSizeChange,
  drawerWidth: controlledDrawerWidth,
  onDrawerWidthChange,
  minSizePx = 420,
  maxSize = "75%",
  windowWidth,
  overlayContainer,
  sideDrawer,
  sideDrawerWidthPx = 0,
  panel,
  children,
}: HostRightRegionProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const [localOverlayHost, setLocalOverlayHost] = useState<HTMLDivElement | null>(null);
  const [innerDrawerWidth, setInnerDrawerWidth] = useState(DEFAULT_DRAWER_WIDTH);
  const [storedSize, setStoredSize] = useState<string | number>(() =>
    resolveSize(panelSize, minSizePx)
  );
  const selfWidth = useWindowWidth(hostRef);
  const measuredWindowWidth = windowWidth !== undefined ? windowWidth : selfWidth;

  // Rule: under 900 px window width -> drawer form; at 900 px and above -> docked,
  // provided the inner split can hold the 420 px docked minimum without crushing below it.
  const minDockedHostWidth = minSizePx + MIN_TRANSCRIPT_BESIDE_DOCKED_PX + sideDrawerWidthPx;
  const belowWindowBreakpoint =
    measuredWindowWidth !== null && measuredWindowWidth < DRAWER_BREAKPOINT_PX;
  const cannotFitDockedMin = selfWidth !== null && selfWidth < minDockedHostWidth;
  const useDrawer = belowWindowBreakpoint || cannotFitDockedMin;

  const effectiveDrawerWidth = controlledDrawerWidth ?? innerDrawerWidth;
  const activeOverlayHost = overlayContainer !== undefined ? overlayContainer : localOverlayHost;
  const dockedDefaultSize =
    syncedSizePercent !== undefined ? `${syncedSizePercent}%` : storedSize;

  const handleDrawerWidthChange = (next: number) => {
    setInnerDrawerWidth(next);
    onDrawerWidthChange?.(next);
  };

  const handleLayoutChanged = (layout: Layout, meta: { isUserInteraction: boolean }) => {
    const percent = layout[RIGHT_ID];
    if (!meta.isUserInteraction || percent === undefined) return;
    const rounded = Math.round(percent * 10) / 10;
    setStoredSize(`${rounded}%`);
    onDockedSizeChange?.(rounded);
  };

  if (useDrawer) {
    return (
      <div className="relative flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={hostRef}>
        <OverlayContainerContext.Provider value={activeOverlayHost}>
          <ResizableDrawer
            breakpointBasis="viewport"
            content={panel}
            header={<span className="sr-only">{panelTitle}</span>}
            inlineBreakpoint={9999}
            maxWidth={720}
            minWidth={minSizePx}
            modal={false}
            onOpenChange={next => onPanelOpenChange?.(next)}
            onWidthChange={handleDrawerWidthChange}
            open={panelOpen}
            title={panelTitle}
            width={effectiveDrawerWidth}
          >
            <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
              {children}
            </div>
          </ResizableDrawer>
        </OverlayContainerContext.Provider>
        {overlayContainer === undefined ? (
          <div
            className="contain-paint pointer-events-none absolute inset-0 z-40 [&:not(:empty)]:pointer-events-auto"
            data-slot="host-window-drawer-overlay"
            ref={setLocalOverlayHost}
          />
        ) : null}
      </div>
    );
  }

  return (
    <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={hostRef}>
      <ResizablePanelGroup
        className="min-h-0 min-w-0 flex-1"
        data-testid="host-session-window-split"
        key={syncedSizeRevision}
        onLayoutChanged={handleLayoutChanged}
        orientation="horizontal"
      >
        <ResizablePanel id={MAIN_ID} minSize="25%" style={{ overflow: "hidden" }}>
          <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden">{children}</div>
        </ResizablePanel>
        {panelOpen ? (
          <>
            <ResizableHandle
              aria-label={`Resize ${panelTitle} panel`}
              data-testid="host-panel-resize-handle"
            />
            <ResizablePanel
              defaultSize={dockedDefaultSize}
              id={RIGHT_ID}
              maxSize={maxSize}
              minSize={minSizePx}
              style={{ overflow: "hidden" }}
            >
              {panel}
            </ResizablePanel>
          </>
        ) : null}
      </ResizablePanelGroup>
      {sideDrawer}
    </div>
  );
}
