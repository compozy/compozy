import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useQueryClient } from "@tanstack/react-query";

import { notifyUser } from "@/lib/user-feedback";
import { reopenBrowserWindowPage } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";

import { browserWindowCommands } from "../lib/browser-window-commands";
import {
  browserHomeKey,
  browserHomeRoute,
  browserWindowInstanceKey,
} from "../lib/browser-window-identity";
import { browserHomeScope } from "../lib/browser-window-scope";
import { sameOsWindowRoute } from "../lib/window-manager-route";
import { browserWindowsStore, shownPage } from "../stores/browser-windows-store";
import { useOsShell } from "./use-os-shell";

/**
 * Returns what the operator closed last: a page of the Browser on screen, a Browser that closed
 * with its last page on this desktop and in this profile, else a window.
 */
export function useReopenClosed() {
  const { manager } = useOsShell();
  const client = useQueryClient();
  const { destination: profile } = useProfileReadScope();
  return (focusedWindowId: string | null) => {
    const browser = browserWindowCommands(focusedWindowId);
    const { lastClose, restoring } = browserWindowsStore.getSnapshot().context;
    const partition = manager.getState().client?.workspaceId ?? null;
    const inScope = lastClose && lastClose.partition === partition && lastClose.profile === profile;
    const retryHere =
      inScope &&
      lastClose.windowId === focusedWindowId &&
      (lastClose.retry || lastClose.promptShown);
    if (browser && !retryHere) {
      browser.reopenPage();
      return;
    }
    if (!inScope) {
      void manager.reopenWindow().completion;
      return;
    }
    const { home, windowId, pageToReopen } = lastClose;
    if (restoring?.pageToReopen === pageToReopen) return;
    browserWindowsStore.trigger.restoreStarted();
    const restoredBrowser = () => {
      const state = manager.getState();
      const window = state.windows[windowId];
      return window?.app === "browser" &&
        (state.client?.workspaceId ?? null) === partition &&
        browserWindowInstanceKey(window.route, partition) === browserHomeKey(home)
        ? window
        : undefined;
    };
    // Another client can restore the expected Browser between attempts.
    const pageOnly = lastClose.promptShown || (lastClose.retry && restoredBrowser());
    const restored = pageOnly ? Promise.resolve(true) : manager.reopenWindow().completion;
    const selection = restored.then(opened => {
      if (!opened) return undefined;
      if (lastClose.retry?.selection) return lastClose.retry.selection;
      const window = restoredBrowser();
      return window ? { route: window.route, page: shownPage(window) } : undefined;
    });
    let retry: typeof lastClose.retry;
    let consumed: typeof lastClose.consumed;
    // Leave can advance the window close while a previous page still needs a retry.
    const target = lastClose.retry?.target ?? pageToReopen();
    void Promise.all([selection, target])
      .then(async ([initial, closed]) => {
        if (!closed) return;
        if (lastClose.consumed?.tab_id === closed.tab_id && lastClose.consumed.life === closed.life)
          return;
        // A successful command can restore a different window from shared history.
        if (!initial || !restoredBrowser()) {
          retry = { target: closed };
          return;
        }
        retry = { target: closed, selection: initial };
        const tab = await reopenBrowserWindowPage(
          client,
          browserHomeScope(home, profile),
          closed,
          lastClose.retry ? home.sessionId : undefined
        );
        retry = undefined;
        consumed = closed;
        // Keep the recovered tab in the strip when the operator has already selected another page.
        const current = restoredBrowser();
        if (
          !tab ||
          !current ||
          !sameOsWindowRoute(current.route, initial.route) ||
          shownPage(current) !== initial.page
        )
          return;
        browserWindowsStore.trigger.pageSelected({ windowId });
        manager.navigateWindow(windowId, browserHomeRoute(home, tab.tab_id), "replace");
      })
      .catch(() => {
        notifyUser({
          message: m.browser_could_not_reopen_the_tab({}, { locale: getLocale() }),
          tone: "error",
        });
      })
      .finally(() =>
        browserWindowsStore.trigger.restoreFinished({ close: lastClose, retry, consumed })
      );
  };
}
