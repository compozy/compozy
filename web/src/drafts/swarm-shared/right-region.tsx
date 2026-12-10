/**
 * Right-region stand-in modeled on `session-window-right-panel.tsx:74-96` (`_uiux.md` §S2).
 * Keeps ONE permanently mounted outer host element so resizing across the 900 px boundary
 * (390 px ↔ 1440 px ↔ 2084 px) never detaches `ResizeObserver`.
 * Below 900 px (measured window width or host width) uses `ResizableDrawer`; at 900 px and
 * above uses docked `ResizablePanelGroup` (min 420 px, default 45%, max 75%). States may
 * still force a form via `drawerFallback` or `panelMode`.
 */
import { useRef, useState, type ReactNode } from "react";

import {
  ResizableDrawer,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  type Layout,
} from "@compozy/ui";

import { useContainerNarrow } from "./hooks/use-container-narrow";

export type PanelSizePreset = "default" | "min" | "max" | string | number;
export type PanelFormMode = "auto" | "docked" | "drawer";

export interface RightRegionProps {
  panelTitle: string;
  panelOpen: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  panelSize?: PanelSizePreset;
  minSizePx?: number;
  maxSize?: string;
  /** Forces the drawer fallback regardless of viewport width (for S2 narrow-split states). */
  drawerFallback?: boolean;
  /** Optional explicit form override (`"auto"` chooses from measured window width). */
  panelMode?: PanelFormMode;
  /** Measured window-narrow flag from `SwarmWindow` (< 900 px); falls back to own host measurement. */
  narrowWindow?: boolean;
  panel: ReactNode;
  children: ReactNode;
}

const MAIN_PANEL_ID = "session-main";
const EXT_PANEL_ID = "session-extension-panel";

function resolveDefaultSize(size: PanelSizePreset | undefined, minSizePx: number): string | number {
  if (size === undefined || size === "default") return "45%";
  if (size === "min") return minSizePx;
  if (size === "max") return "75%";
  return size;
}

export function RightRegion({
  panelTitle,
  panelOpen,
  onPanelOpenChange,
  panelSize = "default",
  minSizePx = 420,
  maxSize = "75%",
  drawerFallback = false,
  panelMode = "auto",
  narrowWindow,
  panel,
  children,
}: RightRegionProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const hostNarrow = useContainerNarrow(hostRef, 900);
  const [drawerWidth, setDrawerWidth] = useState(460);
  const [storedSize, setStoredSize] = useState<string | number>(() =>
    resolveDefaultSize(panelSize, minSizePx)
  );

  const effectiveNarrow = narrowWindow ?? hostNarrow;
  const useDrawer =
    panelMode === "drawer" || drawerFallback
      ? true
      : panelMode === "docked"
        ? false
        : effectiveNarrow;

  const handleLayoutChanged = (layout: Layout, meta: { isUserInteraction: boolean }) => {
    const percent = layout[EXT_PANEL_ID];
    if (!meta.isUserInteraction || percent === undefined) return;
    setStoredSize(`${Math.round(percent * 10) / 10}%`);
  };

  return (
    <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden" ref={hostRef}>
      {useDrawer ? (
        <ResizableDrawer
          breakpointBasis="container"
          content={panel}
          header={<span className="sr-only">{panelTitle}</span>}
          inlineBreakpoint={900}
          maxWidth={720}
          minWidth={minSizePx}
          modal={false}
          onOpenChange={next => onPanelOpenChange?.(next)}
          onWidthChange={setDrawerWidth}
          open={panelOpen}
          title={panelTitle}
          width={drawerWidth}
        >
          <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            {children}
          </div>
        </ResizableDrawer>
      ) : (
        <ResizablePanelGroup
          className="min-h-0 min-w-0 flex-1"
          data-testid="session-window-split"
          onLayoutChanged={handleLayoutChanged}
          orientation="horizontal"
        >
          <ResizablePanel id={MAIN_PANEL_ID} minSize="25%" style={{ overflow: "hidden" }}>
            <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden">{children}</div>
          </ResizablePanel>
          {panelOpen ? (
            <>
              <ResizableHandle aria-label={`Resize ${panelTitle} panel`} />
              <ResizablePanel
                defaultSize={storedSize}
                id={EXT_PANEL_ID}
                maxSize={maxSize}
                minSize={minSizePx}
                style={{ overflow: "hidden" }}
              >
                {panel}
              </ResizablePanel>
            </>
          ) : null}
        </ResizablePanelGroup>
      )}
    </div>
  );
}
