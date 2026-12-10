import { useRef, useState } from "react";

import { useWindowWidth } from "./use-window-width";

/** Breakpoints match the production session window chrome. */
const SHELL_COMPACT_MENUBAR_PX = 640;
const RAIL_AUTO_HIDE_BREAKPOINT_PX = 640;
const SIDE_DRAWER_MIN_WINDOW_PX = 900;

/** True while the measured width is unknown or at least `minPx`. */
function widthAllows(width: number | null, minPx: number): boolean {
  return width === null || width >= minPx;
}

/**
 * Measures the host shell and window body, then derives the responsive chrome:
 * compact menubar, rail auto-hide, and the docked side drawer.
 */
export function useHostWindowLayout({
  railClosed,
  wantsSideDrawer,
}: {
  railClosed: boolean;
  wantsSideDrawer: boolean;
}) {
  const [railOpen, setRailOpen] = useState(!railClosed);
  const [overlayHost, setOverlayHost] = useState<HTMLDivElement | null>(null);
  const shellRef = useRef<HTMLDivElement>(null);
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const shellWidth = useWindowWidth(shellRef);
  const windowWidth = useWindowWidth(windowBodyRef);

  return {
    shellRef,
    windowBodyRef,
    windowWidth,
    overlayHost,
    setOverlayHost,
    toggleRail: () => setRailOpen(prev => !prev),
    compactMenubar: shellWidth !== null && shellWidth < SHELL_COMPACT_MENUBAR_PX,
    showRail: railOpen && widthAllows(windowWidth, RAIL_AUTO_HIDE_BREAKPOINT_PX),
    showDockedSideDrawer: wantsSideDrawer && widthAllows(windowWidth, SIDE_DRAWER_MIN_WINDOW_PX),
  };
}
