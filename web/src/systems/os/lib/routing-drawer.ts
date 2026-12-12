import { SESSION_BOARD_DRAWER_SEARCH_KEY } from "@/systems/session";

import type { OsWindow, OsWindowRoute } from "./os-types";
import type { RoutingManager } from "./routing-coordinator-contract";
import { sameOsWindowRoute } from "./window-manager-route";

interface DrawerRequest {
  instanceKey: OsWindow["instanceKey"];
  route: OsWindowRoute;
  completion: Promise<boolean>;
  ownsEntry: () => boolean;
  release: () => void;
}

/** Keep the latest requested drawer separate from the daemon's visible projection. */
export class DrawerNavigation {
  private readonly pending = new Map<string, DrawerRequest>();

  abandon(): void {
    for (const request of this.pending.values()) request.release();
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
   * Pushing discards Forward permanently. A matching snapshot could be another
   * client's change. Before the response, only our command's event can confirm it.
   * Track the push separately so a successful reply behind a newer snapshot
   * still lets the coordinator reconcile the held entry.
   */
  async navigate(
    manager: RoutingManager,
    win: OsWindow,
    route: OsWindowRoute,
    ownsEntry: () => boolean,
    commit: () => boolean
  ): Promise<{ applied: boolean; pushed: boolean }> {
    this.pending.get(win.id)?.release();
    const outcome = manager.navigateWindow(win.id, route, "replace", "confirmed");
    const result = { applied: false, pushed: false };
    if (!outcome.accepted) return result;
    const request: DrawerRequest = {
      instanceKey: win.instanceKey,
      route,
      completion: outcome.completion,
      ownsEntry,
      release: () => {
        if (this.pending.get(win.id) !== request) return;
        this.pending.delete(win.id);
        unsubscribe();
        navigation?.unsubscribe();
      },
    };

    // A reopen queued behind a close initially sees the old open drawer.
    // It cannot confirm the new intent until the projection has moved away.
    let changed = !sameOsWindowRoute(win.route, route);
    const observe = (): void => {
      if (this.pending.get(win.id) !== request) return;
      const state = manager.getState();
      if (!state.client || !ownsEntry()) {
        request.release();
        return;
      }
      const current = state.windows[win.id];
      if (!current || state.focusedId !== win.id || current.instanceKey !== win.instanceKey) return;
      if (!sameOsWindowRoute(current.route, route)) {
        changed = true;
        return;
      }
      if (!changed || !(navigation?.visible(result.applied) ?? result.applied)) return;
      request.release();
      result.pushed = commit();
    };
    const navigation = outcome.observeNavigation?.(observe);
    const unsubscribe = manager.subscribe(observe);
    this.pending.set(win.id, request);
    try {
      observe();
      result.applied = await outcome.completion;
      if (result.applied) observe();
      return result;
    } finally {
      request.release();
    }
  }
}
