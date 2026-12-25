import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { itemBindingSearch } from "@/systems/workspace/scope";

import { matchTerminalInstance } from "./app-catalog";
import type { OsWindow, OsWindowRoute } from "./os-types";

/** The Terminal route of one live terminal, bound to the project and computer that own it. */
export function terminalWindowRoute(
  workspaceId: string | undefined,
  terminalId: string,
  computerId?: ComputerId
): OsWindowRoute {
  return {
    pathname: `/terminal/${encodeURIComponent(terminalId)}`,
    search: {
      ...(workspaceId === undefined ? {} : itemBindingSearch(workspaceId)),
      ...(isRemoteComputerId(computerId) ? { computer: normalizeComputerId(computerId) } : {}),
    },
  };
}

/** The windows on screen, on one desktop, that show any of these terminals. */
export function shownTerminalWindows(
  windows: Readonly<Record<string, OsWindow>>,
  desktopId: string | null | undefined,
  terminalIds: readonly string[]
): OsWindow[] {
  const ids = new Set(terminalIds);
  return Object.values(windows).filter(window => {
    if (window.app !== "terminal" || !window.shown || window.desktopId !== desktopId) return false;
    const terminalId = matchTerminalInstance(window.route.pathname);
    return terminalId !== null && ids.has(terminalId);
  });
}
