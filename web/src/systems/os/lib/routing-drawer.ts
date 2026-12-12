import { SESSION_BOARD_DRAWER_SEARCH_KEY } from "@/systems/session";

import type { OsWindow, OsWindowRoute } from "./os-types";
import type { RoutingManager } from "./routing-coordinator-contract";
import { sameOsWindowRoute } from "./window-manager-route";

interface DrawerRequest {
  instanceKey: OsWindow["instanceKey"];
  route: OsWindowRoute;
  completion: Promise<boolean>;
  ownsEntry: () => boolean;
}

/** Keep the latest requested drawer separate from the daemon's visible projection. */
export class DrawerNavigation {
  private readonly pending = new Map<string, DrawerRequest>();

  abandon(): void {
    this.pending.clear();
  }

  requestFor(win: OsWindow): DrawerRequest | undefined {
    const request = this.pending.get(win.id);
    return request?.instanceKey === win.instanceKey &&
      request?.route.pathname === win.route.pathname
      ? request
      : undefined;
  }

  // A queued reopen or a close behind a card switch can expose an intermediate
  // route. Keep the original entry only while this gesture still owns it.
  holdsEntry(win: OsWindow): boolean {
    return this.requestFor(win)?.ownsEntry() ?? false;
  }

  changes(win: OsWindow, route: OsWindowRoute): boolean {
    const key = SESSION_BOARD_DRAWER_SEARCH_KEY;
    const current = this.requestFor(win)?.route ?? win.route;
    return win.app === "session" && current.search[key] !== route.search[key];
  }

  /**
   * Pushing discards Forward permanently. Commit only when the requested drawer
   * becomes visible, even if the snapshot arrives before the acknowledgement.
   */
  async navigate(
    manager: RoutingManager,
    win: OsWindow,
    route: OsWindowRoute,
    ownsEntry: () => boolean,
    commit: () => void
  ): Promise<boolean> {
    const outcome = manager.navigateWindow(win.id, route, "replace", "confirmed");
    if (!outcome.accepted) return false;
    const request = {
      instanceKey: win.instanceKey,
      route,
      completion: outcome.completion,
      ownsEntry,
    };
    this.pending.set(win.id, request);

    // A reopen queued behind a close initially sees the old open drawer.
    // It cannot confirm the new intent until the projection has moved away.
    let changed = !sameOsWindowRoute(win.route, route);
    const observe = () => {
      if (this.pending.get(win.id) !== request) return;
      const state = manager.getState();
      const current = state.windows[win.id];
      if (!current || state.focusedId !== win.id || current.instanceKey !== win.instanceKey) return;
      if (!sameOsWindowRoute(current.route, route)) {
        changed = true;
        return;
      }
      if (!changed) return;
      this.pending.delete(win.id);
      if (ownsEntry()) commit();
    };
    const unsubscribe = manager.subscribe(observe);
    try {
      observe();
      const applied = await outcome.completion;
      if (applied) observe();
      return applied;
    } finally {
      unsubscribe();
      if (this.pending.get(win.id) === request) this.pending.delete(win.id);
    }
  }
}
