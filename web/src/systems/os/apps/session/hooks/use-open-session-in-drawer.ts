import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { SESSION_BOARD_DRAWER_SEARCH_KEY, setSessionWindowView } from "@/systems/session";

import { useOsShell } from "../../../hooks/use-os-shell";
import {
  sessionWindowInstanceKey,
  sessionWindowRouteComputer,
} from "../../../lib/session-window-identity";
import { mruWindowInstance } from "../../../lib/window-instance-lookup";
import {
  useSessionWindowOpenSession,
  type SessionWindowSidebarTarget,
} from "../use-session-window-open-session";

/**
 * Opens a session in this window's drawer (#1052), beside the board or the map, or focuses the
 * window that already shows it, in List. False when another window shows it.
 */
export function useOpenSessionInDrawer(windowId: string, sessionId: string | null) {
  const { coordinator, manager } = useOsShell();
  const openSession = useSessionWindowOpenSession({ windowId, sessionId: sessionId ?? undefined });

  return (target: SessionWindowSidebarTarget): boolean => {
    const state = manager.getState();
    const computerId = normalizeComputerId(target.computerId);
    const matchingWindows = Object.fromEntries(
      Object.entries(state.windows).filter(
        ([, win]) => sessionWindowRouteComputer(win.route) === computerId
      )
    );
    const focusOrder = state.client?.focusOrder ?? [];
    const owner =
      mruWindowInstance(matchingWindows, focusOrder, {
        app: "session",
        instanceKey: sessionWindowInstanceKey(target.sessionId, computerId),
      }) ??
      mruWindowInstance(matchingWindows, focusOrder, {
        app: "session",
        instanceKey: target.sessionId,
      });
    // One window per session: a session another window shows is focused there, in List.
    if (owner && owner.id !== windowId) {
      setSessionWindowView(owner.id, "list");
      if (isRemoteComputerId(computerId)) {
        const search = { ...owner.route.search };
        delete search[SESSION_BOARD_DRAWER_SEARCH_KEY];
        void coordinator
          .userRetarget(owner.id, {
            app: "session",
            instanceKey: sessionWindowInstanceKey(target.sessionId, computerId),
            route: { ...owner.route, search },
          })
          .then(applied => {
            if (applied) void coordinator.userActivateWindow(owner.id);
          });
      } else {
        openSession(target, { newWindow: false, drawer: false });
      }
      return false;
    }
    openSession(target, { newWindow: false, drawer: true });
    return true;
  };
}
