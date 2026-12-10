import { useRef, useState } from "react";

import { useContainerNarrow } from "./use-container-narrow";

/** Below this shell width the menubar takes its compact form. */
const SHELL_COMPACT_MENUBAR_PX = 640;
/** Below this window body width the panel becomes a drawer and the rail hides. */
const NARROW_WINDOW_PX = 900;

export interface UseSwarmWindowChromeInput {
  controlledOpen?: boolean;
  onPanelOpenChange?: (open: boolean) => void;
  railClosed: boolean;
}

/** Shell and window body measurements plus the panel and rail toggles of `SwarmWindow`. */
export function useSwarmWindowChrome({
  controlledOpen,
  onPanelOpenChange,
  railClosed,
}: UseSwarmWindowChromeInput) {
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
