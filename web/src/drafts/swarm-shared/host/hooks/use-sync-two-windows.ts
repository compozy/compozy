import { useState } from "react";

/**
 * Shared right-region store stand-in for two windows displaying the same session
 * (`_uiux.md` §S2, US-019 EC-1): open state, docked percentage size, drawer width,
 * and active tab stay in sync across both windows without remounting the dragged pane.
 */
export function useSyncTwoWindows(initial: {
  open: boolean;
  sizePercent: number;
  drawerWidth: number;
  activeTab: string;
}) {
  const [open, setOpen] = useState(initial.open);
  const [sizePercent, setSizePercent] = useState(initial.sizePercent);
  const [revisions, setRevisions] = useState<Record<string, number>>({
    "win-1": 0,
    "win-2": 0,
  });
  const [drawerWidth, setDrawerWidth] = useState(initial.drawerWidth);
  const [activeTab, setActiveTab] = useState(initial.activeTab);

  const setDockedSize = (percent: number, sourceId: string) => {
    setSizePercent(percent);
    setRevisions(prev => ({
      "win-1": sourceId === "win-1" ? prev["win-1"]! : prev["win-1"]! + 1,
      "win-2": sourceId === "win-2" ? prev["win-2"]! : prev["win-2"]! + 1,
    }));
  };

  return {
    open,
    setOpen,
    sizePercent,
    revisionFor: (windowId: string) => revisions[windowId] ?? 0,
    setDockedSize,
    drawerWidth,
    setDrawerWidth,
    activeTab,
    setActiveTab,
  };
}
