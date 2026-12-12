import { useRef, useState } from "react";

import { useContainerNarrow } from "./use-container-narrow";

const SHELL_COMPACT_MENUBAR_PX = 640;
const NARROW_WINDOW_PX = 900;

export interface UseSpecWindowChromeInput {
  controlledOpen?: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  railClosed: boolean;
}

/** Measures shell and window widths and coordinates panel and rail visibility. */
export function useSpecWindowChrome({
  controlledOpen,
  onPanelOpenChange,
  railClosed,
}: UseSpecWindowChromeInput) {
  const shellRef = useRef<HTMLDivElement>(null);
  const windowBodyRef = useRef<HTMLDivElement>(null);
  const compactMenubar = useContainerNarrow(shellRef, SHELL_COMPACT_MENUBAR_PX);
  const narrowWindow = useContainerNarrow(windowBodyRef, NARROW_WINDOW_PX);
  const [innerPanelOpen, setInnerPanelOpen] = useState(controlledOpen ?? true);
  const [railOpen, setRailOpen] = useState(!railClosed);

  const setPanelOpen = (next: boolean) => {
    setInnerPanelOpen(next);
    onPanelOpenChange?.(next);
  };

  return {
    shellRef,
    windowBodyRef,
    compactMenubar,
    narrowWindow,
    panelOpen: controlledOpen ?? innerPanelOpen,
    setPanelOpen,
    toggleRail: () => setRailOpen(prev => !prev),
    showRail: railOpen && !narrowWindow,
  };
}
