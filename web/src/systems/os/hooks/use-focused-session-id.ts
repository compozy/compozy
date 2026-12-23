import { sessionWindowRouteComputer } from "../lib/session-window-identity";
import { use, useSyncExternalStore } from "react";

import { OsShellContext } from "../contexts/os-shell-context";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { matchFilesInstance, matchSessionInstance } from "../lib/app-catalog";
import type { OsDesktopRuntimeStore } from "../lib/os-types";
import { useDesktop } from "./use-desktop";

/**
 * The session the operator is looking at right now, or null.
 *
 * "Looking at" means the focused window is showing a session *and* that window
 * is on the active desktop and on screen: its tab is active and no collapsed split hides it. This
 * is the client half of focus suppression: the daemon knows a session is
 * watched through the presence lease, and this is what stops the shell
 * announcing something already on screen.
 */
function selectFocusedSessionRoute(state: OsDesktopRuntimeStore) {
  const windowId = state.focusedId;
  if (windowId === null) return null;
  const focused = state.windows[windowId];
  if (focused === undefined || focused.desktopId !== state.activeDesktopId || !focused.shown) {
    return null;
  }
  return focused.route;
}

export function selectFocusedSessionId(state: OsDesktopRuntimeStore): string | null {
  const route = selectFocusedSessionRoute(state);
  return route ? matchSessionInstance(route.pathname) : null;
}

export function selectFocusedSessionComputer(state: OsDesktopRuntimeStore) {
  return sessionWindowRouteComputer(selectFocusedSessionRoute(state) ?? undefined);
}

export function useFocusedSessionId(): string | null {
  return useDesktop(selectFocusedSessionId);
}

const noSubscription = () => () => undefined;

/**
 * `useFocusedSessionId` for surfaces that may also render outside the OS shell (a standalone
 * route, a test): there it is always null.
 */
export function useShellFocusedSessionId(): string | null {
  return useShellSelection(selectFocusedSessionId, null);
}

/** Whether the focused window is the Files window of this project; false outside the OS shell. */
export function useShellFocusedFilesProject(workspaceId: string, computerId?: ComputerId): boolean {
  return useShellSelection(state => {
    const route = selectFocusedSessionRoute(state);
    if (route === null || matchFilesInstance(route.pathname) !== workspaceId) return false;
    const { computer } = route.search;
    return (
      normalizeComputerId(typeof computer === "string" ? computer : undefined) ===
      normalizeComputerId(computerId)
    );
  }, false);
}

function useShellSelection<T extends string | boolean | null>(
  select: (state: OsDesktopRuntimeStore) => T,
  outsideShell: T
): T {
  const projection = use(OsShellContext)?.projection;
  return useSyncExternalStore(
    projection
      ? onChange => {
          const subscription = projection.subscribe(onChange);
          return () => subscription.unsubscribe();
        }
      : noSubscription,
    projection ? () => select(projection.get()) : () => outsideShell,
    () => outsideShell
  );
}
