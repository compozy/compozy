import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { shallowEqual } from "@xstate/store";
import { useCallback } from "react";

import type { OsAttentionBadges } from "../lib/attention-model";
import { dockStripDescriptors, OS_APP_DESCRIPTORS } from "../lib/app-catalog";
import { browserHomeWindows, desktopBrowserHome } from "../lib/browser-window-identity";
import { notifyUser } from "@/lib/user-feedback";
import {
  launchInPlacement,
  launchPlacementForModifiers,
  type LaunchModifiers,
  type LaunchPlacement,
} from "../lib/launch-placement";
import { dockBadgeFor, dockIconForApp, type OsDockItemData } from "../lib/os-dock-model";
import { windowManagerCommandsAvailable } from "../lib/window-manager-command-availability";
import { activationTarget, appRunState, type OsAppRunState } from "../lib/window-instance-lookup";
import { pickLastCreatedSession } from "../lib/last-created-session";
import type { OsAppId, OsPresentation } from "../lib/os-types";
import { useHostedBrowserContext } from "@/systems/computers";
import type { SessionPayload } from "@/systems/session";
import { useAttentionJump } from "./use-attention-jump";
import { useDesktop } from "./use-desktop";
import { useOpenDesktopBrowser } from "./use-open-browser-home";
import { useOpenFilesApp } from "./use-open-files-app";
import { useOsShell } from "./use-os-shell";
import { useSessionLaunchCatalog } from "./use-session-launch-catalog";

export interface DesktopDockModel {
  entries: OsDockItemData[];
  presentation: OsPresentation;
  commandsAvailable: boolean;
  /** Plain activation is focus-first; ⌥ / ⇧ launch a new instance (split / new desktop). */
  handleSelect: (id: string, modifiers?: LaunchModifiers) => void;
  /** An explicit destination from the launcher menu or a modifier click. */
  handleLaunch: (id: string, placement: LaunchPlacement) => void;
  handlePreload: (id: string) => void | Promise<unknown>;
}

export type DockPreload = (app: OsAppId, session: SessionPayload | null) => void | Promise<unknown>;

export interface UseDesktopDockOptions {
  onNewSession: () => void;
  onPreload?: DockPreload;
  /**
   * Catalog truth for the Terminal launcher. When omitted, Terminal stays
   * idle until live catalog data is available; saved windows alone never imply a live terminal.
   */
  terminalLive?: boolean;
  /**
   * Opens the Terminal launcher instead of a window when no Terminal window is
   * open: under All projects the operator picks the project first, and in a
   * project with a ready worktree the operator picks the checkout first.
   */
  onOpenTerminalLauncher?: () => void;
}

/**
 * Dock view-model: registry order with running/active/badge state and
 * focus-first activation. A plain launch that has to open follows the daemon's
 * new-window policy (a tab after the active tab by default).
 */
export function useDesktopDock(
  badges: OsAttentionBadges,
  { onNewSession, onPreload, terminalLive, onOpenTerminalLauncher }: UseDesktopDockOptions
): DesktopDockModel {
  const locale = useLocale();
  const { manager, coordinator } = useOsShell();
  const hosted = useHostedBrowserContext();
  const launchCatalog = useSessionLaunchCatalog();
  const jumpToSession = useAttentionJump();
  const openFiles = useOpenFilesApp();
  const openWorkspaceBrowser = useOpenDesktopBrowser();
  const presentation = useDesktop(state => state.presentation);
  const commandsAvailable = useDesktop(windowManagerCommandsAvailable);
  // Dock state aggregates every instance of an app (ADR-010 §3): the icon
  // lights while any window of that app is live, whatever its instance key.
  const windowStates = useDesktop(state => {
    const byApp: Record<string, OsAppRunState> = {};
    for (const app of Object.keys(OS_APP_DESCRIPTORS) as OsAppId[]) {
      const runState = appRunState(state.windows, state.focusedId, app);
      if (runState !== "closed") byApp[app] = runState;
    }
    return byApp;
  }, shallowEqual);

  const sessionApp = OS_APP_DESCRIPTORS.session;
  // Intent timers retain this callback: only a changed destination or scope should cancel them.
  const handlePreload = useCallback(
    (id: string) => {
      if (!commandsAvailable || !onPreload || !(id in OS_APP_DESCRIPTORS)) return;
      const appId = id as OsAppId;
      const state = manager.getState();
      if (!windowManagerCommandsAvailable(state)) return;
      // Existing windows may be drilled into a detail, so do not warm an unrelated index.
      if (appId !== "session" && appRunState(state.windows, state.focusedId, appId) !== "closed") {
        return;
      }
      return onPreload(
        appId,
        appId === "session" && launchCatalog.ready
          ? pickLastCreatedSession(launchCatalog.sessions)
          : null
      );
    },
    [commandsAvailable, launchCatalog.ready, launchCatalog.sessions, manager, onPreload]
  );
  // The rail keeps catalog order without group seams (shell-rail v2).
  // Hosted browser sessions without `terminal:operate` omit the Terminal item.
  const entries: OsDockItemData[] = [];
  for (const app of dockStripDescriptors()) {
    if (app.id === "terminal" && hosted !== null && !hosted.canOperateTerminal) continue;
    const state = windowStates[app.id];
    entries.push({
      id: app.id,
      name:
        app.id === sessionApp.id ? m.shell_commands_sessions({}, { locale }) : app.title(locale),
      icon: dockIconForApp(app),
      running:
        app.id === "terminal" ? terminalLive === true : state === "open" || state === "focused",
      active: state === "focused" && (app.id !== "terminal" || terminalLive === true),
      badge: dockBadgeFor(app, badges),
      ...(app.id === "browser"
        ? { pendingLogins: badges.browserLogins ?? 0, audible: badges.browserAudible === true }
        : {}),
    });
  }

  // Sessions launches its picker window: the latest session already has its
  // one home (plain click jumps there), so a new placement starts from the list.
  const handleLaunch = (id: string, placement: LaunchPlacement) => {
    if (!commandsAvailable) return;
    if (id === sessionApp.id && !launchCatalog.ready) return;
    // The workspace Browser has one window. Where it is open already, it takes the focus.
    if (id === "browser" && windowStates.browser !== undefined) {
      openWorkspaceBrowser(placement === "split" ? "split" : undefined);
      return;
    }
    void launchInPlacement({ manager, coordinator }, { app: id as OsAppId }, placement);
  };

  const handleSelect = (id: string, modifiers?: LaunchModifiers) => {
    if (!commandsAvailable) return;
    const placement = launchPlacementForModifiers(modifiers);
    if (placement !== null) {
      handleLaunch(id, placement);
      return;
    }
    const appId = id as OsAppId;
    const state = manager.getState();
    if (appId === "session") {
      if (!launchCatalog.ready) return;
      // A catalog wake may still be coalesced when another client creates a
      // session. Resolve this explicit action before deciding to create one.
      void launchCatalog
        .resolveLatest()
        .then(latest => {
          if (latest === null) {
            onNewSession();
            return;
          }
          // A User session omits `workspace_id`; the jump binds it to User.
          jumpToSession({
            sessionId: latest.id,
            agentName: latest.agent_name,
            workspaceId: latest.workspace_id?.trim() ?? "",
          });
        })
        .catch(() =>
          notifyUser({
            message: m.shell_commands_couldnt_load_sessions_try_again({}, { locale }),
            tone: "error",
          })
        );
      return;
    }
    // Files opens or focuses the active project's window, never another project's (US-002.AC-2).
    if (appId === "files" && openFiles !== null) {
      openFiles();
      return;
    }
    // The dock opens the workspace Browser, also from a session Browser while the workspace Browser
    // has no window. Once it has one, activation from a focused Browser cycles the Browsers.
    if (appId === "browser") {
      const partition = state.snapshot?.workspaceId;
      const home = desktopBrowserHome(partition);
      const closed =
        home !== null && browserHomeWindows(state.windows, partition, home).length === 0;
      if (closed || state.windows[state.focusedId ?? ""]?.app !== "browser") {
        openWorkspaceBrowser();
        return;
      }
    }
    // Repeat activation cycles the app's instances (ADR-002).
    const target = activationTarget(
      state.windows,
      state.client?.focusOrder ?? [],
      state.focusedId,
      {
        app: appId,
      }
    );
    if (target === null) {
      if (appId === "terminal" && onOpenTerminalLauncher) {
        onOpenTerminalLauncher();
        return;
      }
      void coordinator.userOpen({ app: appId });
      return;
    }
    void coordinator.userActivateWindow(target.id);
  };

  return { entries, presentation, commandsAvailable, handleSelect, handleLaunch, handlePreload };
}
