import type { RouterHistory } from "@tanstack/react-router";

import { desktopShellBridge } from "./desktop-shell-bridge";

/**
 * Opens the paths of `compozy app open`, notifications and app links in the router, so the page
 * keeps its Browser pages and asks about unsaved edits itself. A plain browser and an older app
 * have no `routes` bridge: the older app loads the path as a new page. Returns the teardown.
 */
export function installDesktopRoutes(history: Pick<RouterHistory, "push">): () => void {
  return desktopShellBridge()?.routes?.onOpen(path => history.push(path)) ?? (() => undefined);
}
