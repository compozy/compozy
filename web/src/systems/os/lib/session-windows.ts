import type { ComputerId } from "@/lib/computer-scope";

import { matchSessionInstance } from "./app-catalog";
import type { OsDesktopRuntimeStore, OsWindow } from "./os-types";
import { sessionWindowRouteComputer } from "./session-window-identity";

export interface SessionWindow {
  window: OsWindow;
  sessionId: string;
}

export type DesktopWindows = Pick<OsDesktopRuntimeStore, "windows" | "client">;

/** The session windows of one computer, the last used one first. */
export function recentSessionWindows(
  { windows, client }: DesktopWindows,
  computerId: ComputerId
): SessionWindow[] {
  const ordered = new Set([...(client?.focusOrder ?? []), ...Object.keys(windows)]);
  return [...ordered].flatMap(id => {
    const window = windows[id];
    if (window?.app !== "session") return [];
    if (sessionWindowRouteComputer(window.route) !== computerId) return [];
    const sessionId = matchSessionInstance(window.route.pathname);
    return sessionId ? [{ window, sessionId }] : [];
  });
}

/** The session windows in the desktop tab of another window, the last used one first. */
export function sessionWindowsBeside(
  state: DesktopWindows,
  windowId: string,
  computerId: ComputerId
): SessionWindow[] {
  const tabId = state.windows[windowId]?.tabId;
  if (!tabId) return [];
  return recentSessionWindows(state, computerId).filter(({ window }) => window.tabId === tabId);
}
