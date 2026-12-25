import { useEffect } from "react";

import type { SideChatWorkspace } from "./use-side-chat-workspace";

function hasOpenOverlay(workspace: SideChatWorkspace) {
  return (
    workspace.deleteDialogSideId ||
    workspace.closeConfirmSideId ||
    workspace.switcherOpen ||
    workspace.closedPopoverOpen ||
    workspace.moreActionsOpen ||
    workspace.mcpPopoverOpen ||
    document.querySelector('[data-slot="popover-content"], [role="menu"], [role="dialog"]')
  );
}

function handlePanelKey(event: KeyboardEvent, workspace: SideChatWorkspace, viewer: boolean) {
  if (event.key !== "Escape" && event.key !== "F2") return;
  if (!workspace.panelOpen || hasOpenOverlay(workspace)) return;
  if (event.key === "F2") {
    if (viewer || workspace.subagentDrillIn || !workspace.activeSide) return;
    event.preventDefault();
    workspace.setRenamingSideId(workspace.activeSide.id);
    return;
  }
  if (workspace.renamingSideId) workspace.setRenamingSideId(null);
  else if (workspace.subagentDrillIn) workspace.setSubagentDrillIn(null);
  else workspace.setPanelOpen(false);
}

export function useSideChatHotkeys(workspace: SideChatWorkspace, viewer: boolean) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return;
      if ((event.metaKey || event.ctrlKey) && event.altKey && event.key.toLowerCase() === "s") {
        event.preventDefault();
        workspace.setSwitcherOpen(false);
        workspace.setPanelOpen(prev => !prev);
        return;
      }
      handlePanelKey(event, workspace, viewer);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [workspace, viewer]);
}
