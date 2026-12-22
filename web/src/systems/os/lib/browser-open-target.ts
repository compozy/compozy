import { ensureDesktopGuest } from "@/systems/browser/lib/desktop-guest-layer";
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

export function subscribeBrowserTabOpen(_open: (target: OsOpenTarget) => void) {
  const bridge = desktopBrowserBridge();
  return bridge?.on("open_tab", ({ tab_id, driver_gen }) => {
    if (typeof tab_id === "string") ensureDesktopGuest(bridge, tab_id, Number(driver_gen));
  });
}
