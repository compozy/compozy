import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import {
  requestSessionSideToggle,
  requestSessionTerminalToggle,
  requestWindowSessionRewindPicker,
} from "@/systems/session";
import { requestSessionPanelToggle } from "@/systems/session-panels/right-region";

import { matchBrowserInstance } from "./app-catalog";
import { desktopBrowserBridge } from "./desktop-shell-bridge";
import { sessionWindowRouteComputer } from "./session-window-identity";
import type { OsDesktopRuntimeStore } from "./os-types";
import type { PaletteClientOpHandler } from "./cmd-palette-client-op-context";
import { CMD_PALETTE_DAEMON_OPS } from "./cmd-palette-daemon-ops";
import { CMD_PALETTE_WINDOW_OPS } from "./cmd-palette-window-ops";

export type {
  PaletteClientOpContext,
  PaletteClientOpHandler,
  PaletteShellHandlers,
} from "./cmd-palette-client-op-context";

export function focusedBrowserTab(state: OsDesktopRuntimeStore, desktopOnly = false) {
  const focused = state.focusedId === null ? undefined : state.windows[state.focusedId];
  if (focused?.app !== "browser") return null;
  if (desktopOnly && isRemoteComputerId(sessionWindowRouteComputer(focused.route))) return null;
  return matchBrowserInstance(focused.route.pathname);
}

/** Reads the `profile` argument the daemon declares on `profile.use`. */
function profileArg(payload: unknown): string {
  if (payload === null || typeof payload !== "object") return "";
  // Local dispatch supplies arguments directly; daemon commands wrap them in `args`.
  const args = Reflect.has(payload, "args") ? Reflect.get(payload, "args") : payload;
  if (args === null || typeof args !== "object") return "";
  const profile = Reflect.get(args, "profile");
  return typeof profile === "string" ? profile.trim() : "";
}

/**
 * Shell-level operations: overlays, scope, and the surfaces the palette raises.
 * Window topology lives next door in `cmd-palette-window-ops`.
 */
const SHELL_OPS: ReadonlyMap<string, PaletteClientOpHandler> = new Map<
  string,
  PaletteClientOpHandler
>([
  [
    "browser.annotate",
    context => {
      const tabId = focusedBrowserTab(context.manager.getState());
      if (tabId)
        window.dispatchEvent(new CustomEvent("compozy:browser-annotate", { detail: { tabId } }));
    },
  ],
  [
    "browser.toggle_devtools",
    async context => {
      const tabId = focusedBrowserTab(context.manager.getState(), true);
      const bridge = desktopBrowserBridge();
      if (!tabId || !bridge) return;
      try {
        await bridge.toggleDevTools(tabId);
      } catch {
        notifyUser({
          message: m.shell_commands_could_not_toggle_dev_tools_for_this_browser(
            {},
            { locale: getLocale() }
          ),
          tone: "error",
        });
      }
    },
  ],
  ["palette.open", context => context.shell.openPalette()],
  ["palette.view.sessions", context => context.shell.openPaletteView("sessions")],
  ["shortcuts.cheatsheet", context => context.shell.openCheatsheet()],
  ["processes.left_running", context => context.shell.openLeftRunning()],
  ["sidebar.toggle", context => context.shell.toggleSidebar()],
  ["shell.sessions.toggle", context => context.shell.toggleSessions()],
  ["session.new", context => context.shell.openNewSession()],
  ["scope.global.toggle", context => context.shell.toggleAllProjects()],
  // `profile.use` switches directly; every other profile.* command navigates to
  // the canonical lifecycle flow instead of mutating from here (ADR-016).
  [
    "profile.use",
    (context, payload) =>
      context.reply === undefined
        ? context.shell.useProfile(profileArg(payload))
        : context.shell.useProfile(profileArg(payload), context.reply),
  ],
  ["session.cycle.previous", context => context.shell.cycleSession("previous")],
  ["session.cycle.next", context => context.shell.cycleSession("next")],
  ["session.focus.attention", context => context.shell.focusAttention()],
  // Side chats of the focused session window only (UT-054); the window's host owns the panel.
  [
    "session.side.toggle",
    context => {
      const windowId = context.manager.directionalFocusId();
      if (windowId) requestSessionSideToggle(windowId);
    },
  ],
  // Checkpoint rewind picker of the focused session window only (`_uiux.md` S3).
  [
    "session.rewind",
    context => {
      const windowId = context.manager.directionalFocusId();
      if (windowId) requestWindowSessionRewindPicker(windowId);
    },
  ],
  // The extension panel of the focused session window only (ADR-011 decision 7).
  [
    "session.panel.toggle",
    context => {
      const windowId = context.manager.directionalFocusId();
      if (windowId) requestSessionPanelToggle(windowId);
    },
  ],
  // The terminal of the focused session window, or of the session whose terminal has the focus.
  [
    "session.terminal.toggle",
    context => {
      const windowId = context.manager.directionalFocusId();
      if (windowId) requestSessionTerminalToggle(windowId);
    },
  ],
  ["workspace.picker", context => context.shell.openWorkspaces()],
  ["workspace.cycle.previous", context => context.shell.cycleWorkspace("previous")],
  ["workspace.cycle.next", context => context.shell.cycleWorkspace("next")],
]);

/**
 * The one client-operation table. The palette, the menubar, the keyboard
 * listener and the daemon's own `client_command` frames all resolve through it,
 * so an agent invoking `window.close` against this client runs exactly what ⌘W
 * runs (ADR-006, Safety Invariant 17).
 */
export function paletteClientOp(op: string): PaletteClientOpHandler | null {
  const id = op.trim();
  return (
    SHELL_OPS.get(id) ?? CMD_PALETTE_WINDOW_OPS.get(id) ?? CMD_PALETTE_DAEMON_OPS.get(id) ?? null
  );
}
