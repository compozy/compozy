import { matchBrowserInstance } from "./app-catalog";
import { desktopBrowserBridge } from "./desktop-shell-bridge";
import type { OsOpenTarget, OsWindowRoute } from "./os-types";

export function browserTabTarget(
  tabId: unknown,
  search: OsWindowRoute["search"] = {}
): OsOpenTarget | null {
  if (typeof tabId !== "string") return null;
  const pathname = "/browser/" + tabId;
  if (matchBrowserInstance(pathname) !== tabId) return null;
  return { app: "browser", instanceKey: tabId, route: { pathname, search } };
}

export function subscribeBrowserTabOpen(open: (target: OsOpenTarget) => void) {
  return desktopBrowserBridge()?.on("open_tab", ({ tab_id }) => {
    const target = browserTabTarget(tab_id);
    if (target) open(target);
  });
}
