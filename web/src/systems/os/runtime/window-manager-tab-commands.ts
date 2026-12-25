import { runViewTransition } from "@compozy/ui";

import type {
  OsCloseScope,
  OsNavigateMode,
  OsWindowRoute,
  WindowManagerCommandFence,
  WindowManagerCommandOutcome,
} from "../lib/os-types";
import {
  activateTabCommand,
  closeWindowCommand,
  navigateWindowCommand,
  pinWindowCommand,
  reopenWindowCommand,
  reorderTabCommand,
  retargetWindowCommand,
} from "../lib/window-manager-command-builders";
import { windowManagerStore } from "../stores/window-manager-store";
import { WindowManagerRuntimeCore } from "./window-manager-runtime-core";
import { randomWindowManagerId } from "./window-manager-runtime-helpers";
import {
  windowCloseTargets,
  type WindowCloseGuard,
  type WindowCloseSettled,
} from "../lib/window-close-targets";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import { sameOsWindowRoute } from "../lib/window-manager-route";
import { isOsReducedMotion } from "../lib/reduced-motion";

/**
 * Tab half of the controller: navigation, the tab bar's commands, and guarded
 * closes. It sits between the transport core and the layout runtime.
 */
export abstract class WindowManagerTabRuntime extends WindowManagerRuntimeCore {
  private closeGuard: WindowCloseGuard | null = null;
  private closeSettled: WindowCloseSettled | null = null;
  private closePending = false;
  // Only unpainted frames need a token. A drill in another pane stays independent.
  private readonly scheduledDrills = new Map<string, string>();

  /**
   * Installs operator lifecycle admission; replacing it invalidates pending close requests.
   * `settled` hears how every guarded close it asked about ended, once the command completes.
   */
  setCloseGuard(guard: WindowCloseGuard | null, settled: WindowCloseSettled | null = null): void {
    this.closeGuard = guard;
    this.closeSettled = guard ? settled : null;
  }
  navigateWindow = (
    id: string,
    route: OsWindowRoute,
    mode: OsNavigateMode = "replace",
    projection: "optimistic" | "confirmed" = "optimistic"
  ): WindowManagerCommandOutcome => {
    const command = navigateWindowCommand(id, route, mode);
    if (projection === "confirmed") {
      const binding = this.binding;
      const instanceKey = this.view.windows[id]?.instanceKey;
      const observeNavigation = this.navigationEvents.observe(command, id, instanceKey, route, () =>
        this.binding === binding ? this.view.snapshot : null
      );
      const outcome = this.dispatch(command);
      return outcome.accepted ? { ...outcome, observeNavigation } : outcome;
    }
    const outcome = this.dispatch(command);
    if (!outcome.accepted) return outcome;
    return this.withRouteIntent(id, route, outcome, mode === "push" ? "drill-in" : null);
  };

  /**
   * The daemon owns the route, but the URL and the tab label must not lag a
   * round trip behind the click that caused them: publish the route as an
   * intent until the command settles.
   */
  private withRouteIntent(
    id: string,
    route: OsWindowRoute,
    outcome: WindowManagerCommandOutcome,
    transition: "drill-in" | "drill-out" | null,
    instanceKey?: string | null
  ): WindowManagerCommandOutcome {
    const intentId = randomWindowManagerId("wm-route");
    const previous = this.routeIntent(id);
    // Replacing only the route must keep a pending instance switch (including a clear).
    const key = instanceKey === undefined ? previous?.instanceKey : instanceKey;
    const sourceInstanceKey =
      instanceKey === undefined
        ? previous?.sourceInstanceKey
        : this.snapshot()?.windows[id]?.instanceKey;
    const applyIntent = () => {
      windowManagerStore.trigger.routeIntentSet({
        intent: {
          id: intentId,
          windowId: id,
          route,
          ...(key === undefined ? {} : { instanceKey: key }),
          ...(sourceInstanceKey && sourceInstanceKey !== key ? { sourceInstanceKey } : {}),
        },
      });
      this.publish();
    };
    if (transition && this.animatesInWindow(id)) {
      const binding = this.binding;
      const owner = this.view.windows[id]?.instanceKey;
      this.scheduledDrills.set(id, intentId);
      // A skipped document transition can still run its update on the next frame.
      void runViewTransition(
        () => {
          if (this.scheduledDrills.get(id) !== intentId) return;
          this.scheduledDrills.delete(id);
          if (this.binding !== binding) return;
          const current = this.routeIntent(id);
          if (current && current.id !== previous?.id) return;
          if (this.view.windows[id]?.instanceKey !== owner) return;
          applyIntent();
        },
        { types: [transition] }
      );
    } else {
      applyIntent();
    }
    return {
      accepted: true,
      completion: outcome.completion.then(applied => {
        if (this.scheduledDrills.get(id) === intentId) this.scheduledDrills.delete(id);
        windowManagerStore.trigger.routeIntentCleared({ windowId: id, intentId });
        this.publish();
        return applied;
      }),
    };
  }

  /**
   * In-window drill only: a push/pop inside the focused, on-screen window with
   * motion allowed. Focus changes, remote routes, and everything else stay
   * un-animated.
   */
  private animatesInWindow(id: string): boolean {
    const view = this.view;
    const win = view.windows[id];
    if (!win?.shown || view.focusedId !== id) return false;
    return !isOsReducedMotion(view);
  }

  /**
   * In-place instance switch: the window keeps its place while the daemon
   * re-keys it to another instance and resets its nav stack.
   */
  retargetWindow = (
    id: string,
    instanceKey: string,
    route: OsWindowRoute
  ): WindowManagerCommandOutcome => {
    const outcome = this.dispatch(retargetWindowCommand(id, instanceKey, route));
    if (!outcome.accepted) return outcome;
    return this.withRouteIntent(id, route, outcome, null, instanceKey || null);
  };

  /**
   * Breadcrumb / ⌘[ : the daemon resolves the destination from the nav stack.
   * When the caller already knows the destination and it matches the stack
   * top, it renders optimistically so the drill-out can animate like a push.
   */
  popWindowRoute = (id: string, expectedRoute?: OsWindowRoute): WindowManagerCommandOutcome => {
    const win = this.view.windows[id];
    if (!win || win.navStack.length === 0) {
      return { accepted: false, completion: Promise.resolve(false) };
    }
    const outcome = this.dispatch(navigateWindowCommand(id, null, "pop"));
    const top = win.navStack[win.navStack.length - 1];
    if (!outcome.accepted || !expectedRoute || !top || !sameOsWindowRoute(top, expectedRoute)) {
      return outcome;
    }
    return this.withRouteIntent(id, expectedRoute, outcome, "drill-out");
  };

  reorderTab = (
    windowId: string,
    index: number,
    fence?: WindowManagerCommandFence
  ): WindowManagerCommandOutcome =>
    this.dispatch({ ...reorderTabCommand(windowId, index), ...fence });

  activateTab = (windowId: string): WindowManagerCommandOutcome =>
    this.dispatch(activateTabCommand(windowId));

  pinWindow = (windowId: string, pinned: boolean): WindowManagerCommandOutcome =>
    this.dispatch(pinWindowCommand(windowId, pinned));

  reopenWindow = (): WindowManagerCommandOutcome => this.dispatch(reopenWindowCommand());

  /**
   * Removes one window from the desk without the operator's close guard, so what it shows keeps
   * running: a terminal window leaves the desk and its terminal is not terminated. Refused while
   * an operator close is being confirmed, so it never races that close's fenced command. Fenced to
   * the layout revision the caller inspected: a command queued earlier that repurposes the window
   * moves the revision, so the daemon refuses this close instead of closing what it shows now.
   */
  closeWindowViewOnly = async (windowId: string): Promise<boolean> => {
    if (this.closePending || !windowManagerCommandsAvailable(this.view)) return false;
    return this.dispatch({
      ...closeWindowCommand(windowId),
      expectedRevision: this.view.snapshot?.revision,
    }).completion;
  };

  /**
   * Serializes close admission and fences the final command to the inspected targets and revision.
   * A layout that moved for another reason gets one more try, on its new revision, while the
   * targets still show what the guard admitted.
   */
  closeWindowScoped = async (windowId: string, scope: OsCloseScope): Promise<boolean> => {
    if (!this.closeGuard) return this.dispatch(closeWindowCommand(windowId, scope)).completion;
    if (this.closePending || !windowManagerCommandsAvailable(this.view)) return false;
    const binding = this.binding;
    const guard = this.closeGuard;
    const settled = this.closeSettled;
    const targets = windowCloseTargets(this.view, windowId, scope);
    if (targets.length === 0) return false;
    const identity = (windows: typeof targets) =>
      JSON.stringify(
        windows.map(window => [window.id, window.app, window.instanceKey, window.route])
      );
    const captured = identity(targets);
    const isCurrent = () =>
      this.binding === binding &&
      this.closeGuard === guard &&
      windowManagerCommandsAvailable(this.view) &&
      identity(windowCloseTargets(this.view, windowId, scope)) === captured;
    this.closePending = true;
    let closed = false;
    try {
      if (!(await guard(targets, isCurrent)) || !isCurrent()) return false;
      // Never let a queued close expand to newly opened, unconfirmed tabs.
      const close = (expectedRevision: number | undefined) =>
        this.dispatch({ ...closeWindowCommand(windowId, scope), expectedRevision }).completion;
      const inspected = this.view.snapshot?.revision;
      closed = await close(inspected);
      if (!closed && (await this.awaitConflictRecovery()) && isCurrent()) {
        const moved = this.view.snapshot?.revision;
        if (moved !== inspected) closed = await close(moved);
      }
      return closed;
    } finally {
      this.closePending = false;
      settled?.(closed);
    }
  };
}
