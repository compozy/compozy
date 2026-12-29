import { SESSION_BOARD_DRAWER_SEARCH_KEY } from "@/systems/session";

import { useOsShell } from "../../../hooks/use-os-shell";
import {
  sessionWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../../../lib/session-window-identity";

/** Closes the session drawer of a window. The window keeps the session as its own. */
export function useSessionDrawerClose(windowId: string) {
  const { coordinator, manager } = useOsShell();
  return () => {
    const win = manager.getState().windows[windowId];
    if (!win?.instanceKey) return;
    const search = Object.fromEntries(
      Object.entries(win.route.search).filter(([key]) => key !== SESSION_BOARD_DRAWER_SEARCH_KEY)
    );
    void coordinator.userRetarget(windowId, {
      app: "session",
      instanceKey: sessionWindowInstanceKey(win.instanceKey, sessionWindowRouteComputer(win.route)),
      route: { pathname: win.route.pathname, search },
    });
  };
}
