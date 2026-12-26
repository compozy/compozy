import { createStore } from "@xstate/store";

import { matchBrowserInstance } from "../lib/app-catalog";
import type { BrowserHome } from "../lib/browser-window-identity";
import type { OsWindow, OsWindowRoute } from "../lib/os-types";

/** A page this client shows in a window whose shared route names another one. */
interface LocalSelection {
  tabId: string;
  /** The selection ends when the window's route is no longer this one. */
  pathname: string;
  /** The page of this window that opened the selected one. Its close returns there. */
  openerId?: string;
}

/** Reopen waits for the daemon to confirm that the last page closed. */
interface BrowserClose {
  home: BrowserHome;
  partition: string | null;
  profile: string | undefined;
  canReopenPage: Promise<boolean>;
}

interface BrowserWindowsContext {
  selections: Readonly<Record<string, LocalSelection>>;
  /** The page each Browser showed last, by instance key. */
  lastSeen: Readonly<Record<string, string>>;
  /** When the operator last closed each Browser here, by instance key. */
  closedAt: Readonly<Record<string, number>>;
  /** The most recent Browser close, until another window closes. */
  lastClose: BrowserClose | null;
  /** A later close changes the window that the desktop would restore. */
  closeSequence: number;
}

function without<T>(record: Readonly<Record<string, T>>, key: string) {
  if (!(key in record)) return record;
  const { [key]: _removed, ...rest } = record;
  return rest;
}

/** What this client does with Browser windows. The window layout, which every client shares, has none of it. */
export const browserWindowsStore = createStore({
  context: {
    selections: {},
    lastSeen: {},
    closedAt: {},
    lastClose: null,
    closeSequence: 0,
  } as BrowserWindowsContext,
  on: {
    pageRevealed: (
      context,
      { windowId, tabId, pathname, openerId }: LocalSelection & { windowId: string }
    ) => ({
      ...context,
      selections: { ...context.selections, [windowId]: { tabId, pathname, openerId } },
    }),
    pageSelected: (context, event: { windowId: string }) => ({
      ...context,
      selections: without(context.selections, event.windowId),
    }),
    pageSeen: (context, event: { browser: string; tabId: string }) =>
      context.lastSeen[event.browser] === event.tabId
        ? context
        : { ...context, lastSeen: { ...context.lastSeen, [event.browser]: event.tabId } },
    windowsClosed: (
      context,
      event: { windowIds: readonly string[]; browsers: readonly string[]; at: number }
    ) => ({
      ...context,
      selections: event.windowIds.reduce(without<LocalSelection>, context.selections),
      closedAt: {
        ...context.closedAt,
        ...Object.fromEntries(event.browsers.map(browser => [browser, event.at])),
      },
      lastClose: null,
      closeSequence: context.closeSequence + 1,
    }),
    browserClosed: (context, { home, partition, profile, canReopenPage }: BrowserClose) => ({
      ...context,
      lastClose: { home, partition, profile, canReopenPage },
    }),
    closeRestored: context => ({ ...context, lastClose: null }),
  },
});

/** The page a window shows in this client when it is not the one its route names. */
export function localBrowserSelection(
  selections: BrowserWindowsContext["selections"],
  windowId: string,
  route: Pick<OsWindowRoute, "pathname">
): string | undefined {
  const selection = selections[windowId];
  return selection?.pathname === route.pathname ? selection.tabId : undefined;
}

/** The page a window shows in this client: its own selection, else the one its route names. */
export function shownPage(window: OsWindow): string | undefined {
  const { selections } = browserWindowsStore.getSnapshot().context;
  return (
    localBrowserSelection(selections, window.id, window.route) ??
    matchBrowserInstance(window.route.pathname) ??
    undefined
  );
}
