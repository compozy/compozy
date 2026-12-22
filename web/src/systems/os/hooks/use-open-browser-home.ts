import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { use } from "react";

import {
  browserLandingTab,
  browserQueries,
  browserTabHidden,
  browserTabViewStore,
} from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { GLOBAL_DESKTOP_WORKSPACE_ID } from "@/systems/workspace";

import { OsShellContext } from "../contexts/os-shell-context";
import {
  browserHomeKey,
  browserHomeRoute,
  browserHomeWindows,
  browserRouteHome,
  type BrowserHome,
} from "../lib/browser-window-identity";
import { browserHomeScope } from "../lib/browser-window-scope";
import type { OsOpenTarget } from "../lib/os-types";
import { browserWindowsStore } from "../stores/browser-windows-store";

/** A Browser opens on Start when its list takes longer than this. */
const LANDING_WAIT_MS = 400;

async function landingTabId(client: QueryClient, home: BrowserHome, profile: string) {
  const scope = browserHomeScope(home, profile);
  const pages = await Promise.race([
    client.ensureInfiniteQueryData(browserQueries.tabs(scope, home.sessionId)).catch(() => null),
    new Promise<null>(resolve => setTimeout(resolve, LANDING_WAIT_MS, null)),
  ]);
  const { closed } = browserTabViewStore.getSnapshot().context;
  const tabs = (pages?.pages.flatMap(page => page.tabs ?? []) ?? []).filter(
    tab => !browserTabHidden(closed, scope, tab)
  );
  const { lastSeen } = browserWindowsStore.getSnapshot().context;
  return browserLandingTab(tabs, lastSeen[browserHomeKey(home)])?.tab_id;
}

export interface OpenBrowserOptions extends Pick<OsOpenTarget, "placement"> {
  /** The page to show. Without it, an open Browser keeps its page and a new window picks one. */
  tabId?: string;
  /** Whose tabs these are, when it is not the profile this client acts as. */
  profile?: string;
}

export type OpenBrowserHome = (
  home: BrowserHome,
  options?: OpenBrowserOptions
) => Promise<string | null>;

/** Opens or focuses the one window of a Browser. Null outside the desktop shell. */
export function useOpenBrowserHome(): OpenBrowserHome | null {
  const shell = use(OsShellContext);
  const client = useQueryClient();
  const { destination } = useProfileReadScope();
  if (shell === null) return null;
  return async (home, { tabId, placement, profile = destination } = {}) => {
    const { windows, client: desk } = shell.projection.get();
    const open = browserHomeWindows(windows, desk?.workspaceId, home).length > 0;
    // All projects opens on Start, which lists the pages of each project.
    const start = open || home.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID;
    const page = tabId ?? (start ? undefined : await landingTabId(client, home, profile));
    return shell.coordinator.userOpen({
      app: "browser",
      instanceKey: browserHomeKey(home),
      route: browserHomeRoute(home, page),
      ...(placement ? { placement } : {}),
    });
  };
}

/** Opens or focuses the workspace Browser of the desktop on screen. */
export function useOpenDesktopBrowser(): (placement?: OsOpenTarget["placement"]) => void {
  const shell = use(OsShellContext);
  const openHome = useOpenBrowserHome();
  return placement => {
    const home = browserRouteHome({ search: {} }, shell?.projection.get().snapshot?.workspaceId);
    if (home) void openHome?.(home, { placement });
  };
}
