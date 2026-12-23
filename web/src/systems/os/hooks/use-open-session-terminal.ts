import { use } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { OsShellContext } from "../contexts/os-shell-context";
import { shownTerminalWindows, terminalWindowRoute } from "../lib/session-terminal-windows";

export interface OpenSessionTerminalTarget {
  /** The project that owns the terminal. */
  workspaceId: string | undefined;
  computerId?: ComputerId;
  terminalId: string;
  /** The other terminals of the same session. One on screen gives its place to this terminal. */
  siblingIds?: readonly string[];
}

export type OpenSessionTerminal = (target: OpenSessionTerminalTarget) => Promise<string | null>;

/**
 * Shows a terminal beside its session. Every entry point uses this one function, so a terminal
 * never gets a second window: an open window takes the focus, a sibling on screen changes to this
 * terminal, and only then a split opens. Null outside the desktop shell.
 */
export function useOpenSessionTerminal(): OpenSessionTerminal | null {
  const shell = use(OsShellContext);
  if (shell === null) return null;
  return async ({ workspaceId, computerId, terminalId, siblingIds = [] }) => {
    const target = {
      app: "terminal" as const,
      instanceKey: terminalId,
      route: terminalWindowRoute(workspaceId, terminalId, computerId),
    };
    const { windows, activeDesktopId } = shell.projection.get();
    const open = Object.values(windows).some(
      window => window.app === "terminal" && window.instanceKey === terminalId
    );
    const sibling = open
      ? undefined
      : shownTerminalWindows(windows, activeDesktopId, siblingIds)[0];
    if (sibling && (await shell.coordinator.userRetarget(sibling.id, target))) {
      // A retarget changes the window and leaves the focus where it was.
      await shell.coordinator.userActivateWindow(sibling.id);
      return sibling.id;
    }
    return shell.coordinator.userOpen({ ...target, placement: "split" });
  };
}
