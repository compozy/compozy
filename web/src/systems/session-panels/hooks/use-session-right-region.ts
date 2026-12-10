import { useSelector } from "@xstate/store-react";

import {
  EMPTY_RIGHT_REGION,
  RIGHT_REGION_DEFAULT_SIZE,
  type RightRegionKind,
  type SessionRightRegion,
} from "../lib/right-region";
import { sessionRightRegionStore } from "../stores/right-region-store";

export interface UseSessionRightRegionResult {
  value: SessionRightRegion;
  /** The extension panel shown now; null when the region shows something else. */
  extensionPanel: string | null;
  /** The width of the open extension panel. */
  extensionSize: string;
  open: (kind: RightRegionKind, panel?: string) => void;
  close: (kind?: RightRegionKind, panel?: string) => void;
  toggle: (kind: RightRegionKind, panel?: string) => void;
  /** Review's width without `panel`, else that extension panel's. */
  resize: (size: string, panel?: string) => void;
  selectTab: (panel: string, tab: string) => void;
  /** Opens `panel` by itself once per session (badge `open_once`). */
  autoOpen: (panel: string) => void;
}

/** One session's right region. Every window that shows the session reads the same value. */
export function useSessionRightRegion(sessionId: string): UseSessionRightRegionResult {
  const value = useSelector(
    sessionRightRegionStore,
    snapshot => snapshot.context.bySession[sessionId] ?? EMPTY_RIGHT_REGION
  );
  const extensionPanel =
    sessionId && value.kind === "extension" && value.panel ? value.panel : null;
  const trigger = sessionRightRegionStore.trigger;
  return {
    value: sessionId ? value : EMPTY_RIGHT_REGION,
    extensionPanel,
    extensionSize:
      (extensionPanel && value.sizes.extension[extensionPanel]) || RIGHT_REGION_DEFAULT_SIZE,
    open: (kind, panel) => trigger.opened({ sessionId, kind, panel }),
    close: (kind, panel) => trigger.closed({ sessionId, kind, panel }),
    toggle: (kind, panel) => trigger.toggled({ sessionId, kind, panel }),
    resize: (size, panel) => trigger.resized({ sessionId, size, panel }),
    selectTab: (panel, tab) => trigger.tabSelected({ sessionId, panel, tab }),
    autoOpen: panel => trigger.autoOpened({ sessionId, panel }),
  };
}
