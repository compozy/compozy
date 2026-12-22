import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  GLOBAL_DESKTOP_WORKSPACE_ID,
  USER_SCOPE_SELECTOR,
} from "@/systems/workspace/lib/destination";
import {
  itemBindingSearch,
  WINDOW_BINDING_SEARCH_KEY,
  windowDataScope,
} from "@/systems/workspace/lib/window-data-scope";

import { shownPage } from "../stores/browser-windows-store";
import { matchBrowserInstance, resolveAppDescriptorForPath } from "./app-catalog";
import type { OsOpenTarget, OsWindow, OsWindowRoute } from "./os-types";
import { sessionWindowInstanceKey, sessionWindowRouteComputer } from "./session-window-identity";
import { mruWindowInstance } from "./window-instance-lookup";

/** Route search key that names the session whose Browser a window shows. */
export const BROWSER_SESSION_SEARCH_KEY = "session";
export const BROWSER_START_PATH = "/browser";
export const BROWSER_JOURNAL_PATH = "/browser/journal";

/** One Browser: a session's, or the workspace Browser when `sessionId` is empty. */
export interface BrowserHome {
  /** A project id, `@user`, or `global` for the All projects aggregate. */
  workspaceId: string;
  computerId: ComputerId;
  sessionId: string;
}

/** The session a Browser route names; empty for the workspace Browser. */
export function browserRouteSession(route: Pick<OsWindowRoute, "search"> | undefined): string {
  const session = route?.search[BROWSER_SESSION_SEARCH_KEY];
  return typeof session === "string" ? session.trim() : "";
}

/** The Browser a route names on the desktop of `partition`; null while the partition is unknown. */
export function browserRouteHome(
  route: Pick<OsWindowRoute, "search">,
  partition: string | null | undefined
): BrowserHome | null {
  const scope = windowDataScope(partition, route.search[WINDOW_BINDING_SEARCH_KEY]);
  if (scope === null) return null;
  return {
    workspaceId:
      scope.kind === "all"
        ? GLOBAL_DESKTOP_WORKSPACE_ID
        : scope.kind === "user"
          ? USER_SCOPE_SELECTOR
          : scope.workspaceId,
    computerId: sessionWindowRouteComputer(route),
    sessionId: browserRouteSession(route),
  };
}

/** The workspace Browser of the desktop of `partition`: no session, on this computer. */
export function desktopBrowserHome(partition: string | null | undefined): BrowserHome | null {
  return browserRouteHome({ search: {} }, partition);
}

/**
 * The instance key of a Browser's window. The daemon writes the same keys when it migrates saved
 * layouts (`internal/windowmanager`), so both sides keep one table of examples in their tests.
 */
export function browserHomeKey({ workspaceId, computerId, sessionId }: BrowserHome): string {
  const owner = isRemoteComputerId(computerId)
    ? `${normalizeComputerId(computerId)}:${workspaceId}`
    : workspaceId;
  return sessionId ? `${owner}:session:${sessionId}` : owner;
}

/** The instance key of the window that shows `route`; the Journal is one window per workspace. */
export function browserWindowInstanceKey(
  route: OsWindowRoute,
  partition: string | null | undefined
): string | null {
  const home = browserRouteHome(route, partition);
  if (home === null) return null;
  return route.pathname === BROWSER_JOURNAL_PATH
    ? `${browserHomeKey({ ...home, sessionId: "" })}:journal`
    : browserHomeKey(home);
}

/**
 * A page of a Browser, or its Start view without `tabId`. Each page belongs to a project or User,
 * so the Browser of All projects has only Start.
 */
export function browserHomeRoute(home: BrowserHome, tabId?: string): OsWindowRoute {
  const global = home.workspaceId === GLOBAL_DESKTOP_WORKSPACE_ID;
  return {
    pathname: tabId && !global ? `${BROWSER_START_PATH}/${tabId}` : BROWSER_START_PATH,
    search: {
      ...(global
        ? {}
        : itemBindingSearch(home.workspaceId === USER_SCOPE_SELECTOR ? "" : home.workspaceId)),
      ...(isRemoteComputerId(home.computerId) ? { computer: home.computerId } : {}),
      ...(home.sessionId ? { [BROWSER_SESSION_SEARCH_KEY]: home.sessionId } : {}),
    },
  };
}

/** Whether a route shows a Browser (its pages or Start), rather than the Journal. */
export function isBrowserHomeRoute(route: Pick<OsWindowRoute, "pathname">): boolean {
  return route.pathname === BROWSER_START_PATH || isBrowserPageRoute(route);
}

/**
 * The app and instance a route lands on. Every other app names its instance in the pathname; a
 * Browser window's instance is its Browser, which the search and the desktop name.
 */
export function resolveAppDescriptorForRoute(
  route: OsWindowRoute,
  partition: string | null | undefined
): ReturnType<typeof resolveAppDescriptorForPath> {
  const resolved = resolveAppDescriptorForPath(route.pathname);
  if (resolved?.app.id !== "browser") return resolved;
  return { app: resolved.app, instanceKey: browserWindowInstanceKey(route, partition) };
}

/** The window that shows a page in this client. It comes before the other windows of its Browser. */
export function browserPageView(
  windows: readonly OsWindow[],
  tabId: string | null | undefined
): OsWindow | undefined {
  return tabId ? windows.find(window => shownPage(window) === tabId) : undefined;
}

/**
 * Gives each Browser open its window's identity, whichever surface asked for it. A Browser has one
 * window, so asking for another one focuses it, on the page it shows unless the open names one.
 * Only an operator who opens a page in a split gets a second window, to compare two pages.
 */
export function browserOpenTarget(
  target: OsOpenTarget,
  state: {
    windows: Readonly<Record<string, OsWindow>>;
    focusOrder: readonly string[];
    partition: string | null;
  }
): OsOpenTarget {
  if (target.app !== "browser") return target;
  const route = target.route ?? { pathname: BROWSER_START_PATH, search: {} };
  const instanceKey = browserWindowInstanceKey(route, state.partition);
  if (instanceKey === null) return target;
  const existing = mruWindowInstance(state.windows, state.focusOrder, {
    app: "browser",
    instanceKey,
  });
  const splitsPage =
    target.forceNewInstance === true && target.placement === "split" && isBrowserPageRoute(route);
  if (existing === null || splitsPage) return { ...target, instanceKey, route };
  const { forceNewInstance: _new, afterWindowId: _after, route: _route, ...focus } = target;
  const views = Object.values(state.windows).filter(
    window => window.app === "browser" && window.instanceKey === instanceKey
  );
  const view = browserPageView([existing, ...views], matchBrowserInstance(route.pathname));
  return {
    ...focus,
    instanceKey,
    ...(view && view !== existing ? { windowId: view.id } : {}),
    ...(route.pathname === BROWSER_START_PATH ? {} : { route }),
  };
}

/** Whether a route names a page, rather than Start or the Journal. */
export function isBrowserPageRoute(route: Pick<OsWindowRoute, "pathname">): boolean {
  return matchBrowserInstance(route.pathname) !== null;
}

/** Whether a route names a page and not the session of its Browser. The daemon finds that Browser. */
export function isBrowserPageLink(route: OsWindowRoute): boolean {
  return isBrowserPageRoute(route) && browserRouteSession(route) === "";
}

/**
 * The window that shows the page of `link`, in whichever Browser of the same project and computer.
 * With more than one, the focused window comes first, then the one this client asked for.
 */
export function browserPageWindow(
  state: { windows: Readonly<Record<string, OsWindow>>; focusedId: string | null },
  partition: string | null,
  link: OsWindowRoute,
  requestedId: string
): string | null {
  const asked = browserRouteHome(link, partition);
  if (asked === null) return null;
  const owner = browserHomeKey({ ...asked, sessionId: "" });
  const showing = Object.values(state.windows).flatMap(({ app, id, route }) => {
    if (app !== "browser" || route.pathname !== link.pathname) return [];
    const home = browserRouteHome(route, partition);
    return home !== null && browserHomeKey({ ...home, sessionId: "" }) === owner ? [id] : [];
  });
  return (
    showing.find(id => id === state.focusedId) ??
    showing.find(id => id === requestedId) ??
    showing[0] ??
    null
  );
}

/** The lookup key of the session whose Browser a window shows; null for every other window. */
export function browserWindowSessionKey(win: Pick<OsWindow, "app" | "route">): string | null {
  const sessionId = browserRouteSession(win.route);
  return win.app === "browser" && isBrowserHomeRoute(win.route) && sessionId
    ? sessionWindowInstanceKey(sessionId, sessionWindowRouteComputer(win.route))
    : null;
}

/** The windows that show a Browser on the desktop of `partition`. More than one is an old layout. */
export function browserHomeWindows(
  windows: Readonly<Record<string, OsWindow>>,
  partition: string | null | undefined,
  home: BrowserHome
): OsWindow[] {
  const key = browserHomeKey(home);
  return Object.values(windows).filter(
    window =>
      window.app === "browser" &&
      isBrowserHomeRoute(window.route) &&
      browserWindowInstanceKey(window.route, partition) === key
  );
}
