import { matchBrowserInstance } from "./app-catalog";
import { desktopBrowserBridge } from "./desktop-shell-bridge";

/** A page that the daemon wants a desktop guest for. The message does not tell why. */
export interface BrowserTabOpen {
  tabId: string;
  workspaceId: string;
}

export function subscribeBrowserTabOpen(open: (tab: BrowserTabOpen) => void) {
  return desktopBrowserBridge()?.on("open_tab", ({ tab_id, workspace_id }) => {
    if (typeof tab_id !== "string" || matchBrowserInstance(`/browser/${tab_id}`) !== tab_id) return;
    const workspaceId = typeof workspace_id === "string" ? workspace_id.trim() : "";
    if (workspaceId) open({ tabId: tab_id, workspaceId });
  });
}
