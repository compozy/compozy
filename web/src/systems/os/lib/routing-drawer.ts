import { SESSION_BOARD_DRAWER_SEARCH_KEY } from "@/systems/session";

import type { OsWindow, OsWindowRoute } from "./os-types";
import type { RoutingManager } from "./routing-coordinator-contract";
import { sameOsWindowRoute } from "./window-manager-route";

export function changesDrawer(win: OsWindow, route: OsWindowRoute): boolean {
  const key = SESSION_BOARD_DRAWER_SEARCH_KEY;
  return win.app === "session" && win.route.search[key] !== route.search[key];
}

/**
 * A push discards Forward permanently. Keep the current drawer visible until the
 * manager publishes the new route, then push in that same turn, before Back can
 * run. A streamed snapshot can show it well before the command response.
 */
export async function navigateDrawer(
  manager: RoutingManager,
  windowId: string,
  route: OsWindowRoute,
  commit: () => void
): Promise<boolean> {
  const outcome = manager.navigateWindow(windowId, route, "replace", "confirmed");
  if (!outcome.accepted) return false;
  let committed = false;
  const observe = () => {
    const state = manager.getState();
    if (committed || state.focusedId !== windowId) return;
    if (!sameOsWindowRoute(state.windows[windowId]?.route ?? null, route)) return;
    committed = true;
    commit();
  };
  const unsubscribe = manager.subscribe(observe);
  try {
    observe();
    const applied = await outcome.completion;
    if (applied) observe();
    return applied;
  } finally {
    unsubscribe();
  }
}
