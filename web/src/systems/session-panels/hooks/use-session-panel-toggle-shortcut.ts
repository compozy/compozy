import { useEffect, useEffectEvent } from "react";

import { rightRegionToggleTarget } from "../lib/right-region";
import { subscribeSessionPanelToggle } from "../lib/session-panel-toggle-request";
import { sessionRightRegion, sessionRightRegionStore } from "../stores/right-region-store";

/** Runs `session.panel.toggle` for the session that `sessionId` names. */
export function toggleSessionPanel(sessionId: string, activePanelIds: readonly string[]): void {
  if (!sessionId) return;
  const target = rightRegionToggleTarget(sessionRightRegion(sessionId), activePanelIds);
  if (!target) return;
  if (target.action === "close") {
    sessionRightRegionStore.trigger.closed({ sessionId, kind: "extension" });
    return;
  }
  sessionRightRegionStore.trigger.opened({ sessionId, kind: "extension", panel: target.panel });
}

/**
 * One session window's `session.panel.toggle` handler: the shortcut and the palette command reach
 * the window through its id. `activePanelIds` lists the extension panels active on the session,
 * in display order.
 */
export function useSessionPanelToggleShortcut({
  windowId,
  sessionId,
  activePanelIds,
}: {
  windowId: string;
  sessionId: string;
  activePanelIds: readonly string[];
}): void {
  const onToggle = useEffectEvent(() => toggleSessionPanel(sessionId, activePanelIds));
  useEffect(() => subscribeSessionPanelToggle(windowId, () => onToggle()), [windowId]);
}
