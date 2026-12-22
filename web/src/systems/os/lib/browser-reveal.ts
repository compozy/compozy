import type { BrowserReveal } from "@/systems/browser";

import { matchBrowserInstance, matchSessionInstance } from "./app-catalog";
import {
  browserHomeKey,
  browserHomeRoute,
  browserHomeWindows,
  browserPageView,
  type BrowserHome,
} from "./browser-window-identity";
import type { OsBackgroundOpen, OsDesktopRuntimeStore, OsWindow } from "./os-types";
import { sessionWindowRouteComputer } from "./session-window-identity";
import { normalizeComputerId } from "@/lib/computer-scope";

export interface BrowserRevealContext {
  state: Pick<OsDesktopRuntimeStore, "windows" | "activeDesktopId" | "client">;
  partition: string | null;
  now: number;
  /** When the operator last closed this Browser here. */
  closedAt: number | undefined;
  /** The page a window shows in this client; undefined on Start. */
  shownPage: (window: OsWindow) => string | undefined;
  /** An operator, in any client, controls the page. */
  operatorControls: (tabId: string) => boolean;
  /** The keyboard is in the window or in the page it shows. */
  holdsKeyboard: (window: OsWindow, tabId: string | undefined) => boolean;
}

export type BrowserRevealDecision =
  /** This client shows the page in a window that exists. The route, which others share, stays. */
  | { kind: "select"; windowId: string; tabId: string }
  | { kind: "open"; target: OsBackgroundOpen }
  /** Nothing moves; the page is marked as not seen. */
  | { kind: "signal" };

const SIGNAL: BrowserRevealDecision = { kind: "signal" };

export function browserRevealHome(reveal: BrowserReveal): BrowserHome {
  return {
    workspaceId: reveal.workspace_id,
    computerId: normalizeComputerId(reveal.scope.computerId),
    sessionId: reveal.home_session_id,
  };
}

function onScreen(window: OsWindow, state: BrowserRevealContext["state"]) {
  return window.shown && window.desktopId === state.activeDesktopId;
}

function sessionWindow(home: BrowserHome, state: BrowserRevealContext["state"]) {
  return Object.values(state.windows).find(
    window =>
      window.app === "session" &&
      matchSessionInstance(window.route.pathname) === home.sessionId &&
      sessionWindowRouteComputer(window.route) === home.computerId &&
      onScreen(window, state)
  );
}

/** The window of a Browser: the one that shows `tabId`, the one on screen, else the last one used. */
export function browserHomeWindow(
  home: BrowserHome,
  { state, partition }: Pick<BrowserRevealContext, "state" | "partition">,
  tabId?: string
) {
  const windows = browserHomeWindows(state.windows, partition, home);
  const order = state.client?.focusOrder ?? [];
  const recency = (window: OsWindow) => {
    const index = order.indexOf(window.id);
    return index < 0 ? order.length : index;
  };
  return (
    browserPageView(windows, tabId) ??
    windows.find(window => onScreen(window, state)) ??
    windows.sort((a, b) => recency(a) - recency(b))[0]
  );
}

/**
 * What an agent's request to show a page does in this client. It shows only beside a session the
 * operator has in view, and it never takes the keyboard or a page the operator controls.
 */
export function decideBrowserReveal(
  reveal: BrowserReveal,
  context: BrowserRevealContext
): BrowserRevealDecision {
  const home = browserRevealHome(reveal);
  if (!home.sessionId || context.now - reveal.receivedAt >= reveal.expires_in_ms) return SIGNAL;
  const session = sessionWindow(home, context.state);
  if (!session) return SIGNAL;
  const turnStartedAt = reveal.receivedAt - reveal.turn_age_ms;
  if (context.closedAt !== undefined && context.closedAt >= turnStartedAt) return SIGNAL;
  const existing = browserHomeWindow(home, context, reveal.tab_id);
  if (!existing) {
    if (matchBrowserInstance(`/browser/${reveal.tab_id}`) === null) return SIGNAL;
    return {
      kind: "open",
      target: {
        app: "browser",
        instanceKey: browserHomeKey(home),
        route: browserHomeRoute(home, reveal.tab_id),
        desktopId: session.desktopId,
        besideWindowId: session.id,
      },
    };
  }
  const shown = context.shownPage(existing);
  if (shown !== undefined && context.operatorControls(shown)) return SIGNAL;
  if (context.holdsKeyboard(existing, shown)) return SIGNAL;
  return { kind: "select", windowId: existing.id, tabId: reveal.tab_id };
}
