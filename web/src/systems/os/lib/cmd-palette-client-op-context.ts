import type { OsDesktopRuntimeStore, OsSplitEdge, WindowManagerController } from "./os-types";
import type { FocusDirection } from "./window-manager-types";
import type { WindowManagerClientCommandReply } from "./window-manager-client-command-frames";

/**
 * Everything a `client_op` needs to run in the attached client.
 *
 * The seam owns *which* operation runs; this object owns *what it can touch*.
 * Handlers read live state through `manager.getState()` rather than a captured
 * snapshot, because a command can be dispatched long after the surface that
 * offered it rendered.
 */
export interface PaletteShellHandlers {
  openPalette(): void;
  openPaletteView(viewId: string): void;
  openCheatsheet(): void;
  /** Opens "Processes left running" (processes of sessions that are no longer running). */
  openLeftRunning(): void;
  openDesktops(): void;
  openWorkspaces(): void;
  openNewSession(): void;
  toggleSessions(): void;
  toggleSidebar(): void;
  toggleAllProjects(): void;
  /** Switches the active profile through the canonical selection route. */
  useProfile(profile: string, beforeSwitch?: () => void): void | Promise<unknown>;
  cycleWorkspace(direction: "previous" | "next"): void;
  cycleSession(direction: "previous" | "next"): void;
  focusAttention(): void;
  /** Opens a fresh tab (after this window's tab when given) and hands the palette its destination. */
  openNewTab(afterWindowId: string | null): void;
  /** Splits the focused window with a fresh New tab pane on `edge` and hands the palette its destination. */
  openSplit(edge: OsSplitEdge): void;
  /** Returns the last page closed in the Browser on screen, else the last window closed. */
  reopenClosed(focusedWindowId: string | null): void;
  /** Tab and window activation owns exactly one URL write (US-020). */
  activateWindow(windowId: string): void;
  /** Directional focus; the keyboard follows it into the window it lands on (#1655). */
  focusDirection(direction: FocusDirection): void;
  /**
   * Raises the palette on a command's argument or confirmation step. A chord or
   * a menu item can reach a command that declares either, so the surface that
   * asks has to be reachable from outside the palette tree.
   */
  openPaletteExecution(): void;
}

export interface PaletteClientOpContext {
  readonly manager: WindowManagerController;
  readonly shell: PaletteShellHandlers;
  /** Completes a delegated command before a successful scope change disconnects it. */
  readonly reply?: WindowManagerClientCommandReply;
  /** Same port local dispatch uses for `navigate` actions. */
  readonly navigate: (
    app: string,
    pathname: string | null,
    search?: Record<string, string>
  ) => void;
  /** Same port local dispatch uses for `url` actions. */
  readonly openUrl: (url: string) => void;
}

export type PaletteClientOpHandler = (
  context: PaletteClientOpContext,
  payload: unknown
) => void | Promise<unknown>;

export function currentState(context: PaletteClientOpContext): OsDesktopRuntimeStore {
  return context.manager.getState();
}
