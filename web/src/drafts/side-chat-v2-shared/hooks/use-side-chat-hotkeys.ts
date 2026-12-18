import { useEffect } from "react";

import type { SideChatWorkspace } from "./use-side-chat-workspace";

export function useSideChatHotkeys(workspace: SideChatWorkspace) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.altKey && event.key.toLowerCase() === "s") {
        event.preventDefault();
        workspace.setPanelOpen(prev => !prev);
        return;
      }
      if (event.key !== "Escape" || event.defaultPrevented) return;
      const overlayOpen =
        Boolean(workspace.deleteDialogSideId) ||
        Boolean(workspace.closeConfirmSideId) ||
        workspace.closedPopoverOpen ||
        workspace.moreActionsOpen ||
        workspace.mcpPopoverOpen ||
        document.querySelector('[data-slot="popover-content"], [role="menu"], [role="dialog"]');
      if (overlayOpen) return;
      if (workspace.renamingSideId) workspace.setRenamingSideId(null);
      else if (workspace.subagentDrillIn) workspace.setSubagentDrillIn(null);
      else if (workspace.panelOpen) workspace.setPanelOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [workspace]);
}
