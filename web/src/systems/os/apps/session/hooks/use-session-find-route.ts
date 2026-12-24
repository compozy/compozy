import { useEffect, useEffectEvent } from "react";

import { consumeSessionFindSearch, takeSessionFindTarget } from "@/systems/session";

import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";

/**
 * Reads the one-time Find keys of a window route that another client or an agent wrote, then
 * replaces the route without them. A saved layout keeps no text of a search, and a reload does not
 * search again.
 */
export function useSessionFindRoute(
  windowId: string,
  sessionId: string | null,
  computerId: string
): void {
  const { manager } = useOsShell();
  const route = useDesktop(state => state.windows[windowId]?.route);
  const pending = sessionId !== null && takeSessionFindTarget(route?.search) !== null;
  const consume = useEffectEvent(() => {
    if (sessionId === null || route === undefined) return;
    const search = consumeSessionFindSearch(route.search, { computerId, sessionId });
    if (search !== null) manager.navigateWindow(windowId, { ...route, search }, "replace");
  });
  useEffect(() => {
    if (pending) consume();
  }, [pending]);
}
