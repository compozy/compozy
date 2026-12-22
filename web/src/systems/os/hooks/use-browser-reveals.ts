import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import {
  browserTabKey,
  browserTabViewStore,
  cachedBrowserTab,
  subscribeBrowserReveals,
  useBrowserCatalogStream,
  type BrowserReveal,
} from "@/systems/browser";

import type { OsShellHandle } from "../contexts/os-shell-context";
import { matchBrowserInstance } from "../lib/app-catalog";
import { browserRevealHome, decideBrowserReveal } from "../lib/browser-reveal";
import { browserHomeKey } from "../lib/browser-window-identity";
import type { OsWindow } from "../lib/os-types";
import { desktopBrowserScope } from "../lib/browser-window-scope";
import { browserWindowsStore, localBrowserSelection } from "../stores/browser-windows-store";

/** The page a window shows in this client: its own selection, else the one its route names. */
export function shownPage(window: OsWindow): string | undefined {
  const { selections } = browserWindowsStore.getSnapshot().context;
  return (
    localBrowserSelection(selections, window.id, window.route) ??
    matchBrowserInstance(window.route.pathname) ??
    undefined
  );
}

/** A desktop page is drawn outside its window, in its own stage. */
function holdsKeyboard(window: OsWindow, tabId: string | undefined) {
  const focused = document.activeElement;
  if (!focused || focused === document.body) return false;
  return (
    focused.closest(`[data-window-id="${CSS.escape(window.id)}"]`) !== null ||
    (tabId !== undefined && focused.closest(`[data-browser-guest="${CSS.escape(tabId)}"]`) !== null)
  );
}

function applyReveal(client: QueryClient, shell: OsShellHandle, reveal: BrowserReveal) {
  const state = shell.manager.getState();
  const key = browserTabKey(reveal.scope, reveal.tab_id);
  const decision = decideBrowserReveal(reveal, {
    state,
    partition: state.client?.workspaceId ?? null,
    now: Date.now(),
    closedAt:
      browserWindowsStore.getSnapshot().context.closedAt[browserHomeKey(browserRevealHome(reveal))],
    shownPage,
    operatorControls: tabId =>
      cachedBrowserTab(client, reveal.scope, tabId)?.control.owner.startsWith("human:") ?? false,
    holdsKeyboard,
  });
  if (decision.kind === "open") {
    browserTabViewStore.trigger.tabRevealed({ key });
    shell.manager.openInBackground(decision.target);
    return;
  }
  const window = decision.kind === "select" ? state.windows[decision.windowId] : undefined;
  // A page that is on screen already has nothing to tell.
  if (
    window?.shown &&
    window.desktopId === state.activeDesktopId &&
    shownPage(window) === reveal.tab_id
  )
    return;
  browserTabViewStore.trigger.tabRevealed({ key });
  if (!window) return;
  browserWindowsStore.trigger.pageRevealed({
    windowId: window.id,
    tabId: reveal.tab_id,
    pathname: window.route.pathname,
  });
}

/** Keeps the desktop's Browser catalog live and shows the pages that agents ask to show. */
export function useBrowserReveals(
  shell: OsShellHandle,
  {
    workspaceId,
    profile,
    enabled,
  }: { workspaceId: string | null; profile: string; enabled: boolean }
) {
  const client = useQueryClient();
  useBrowserCatalogStream(desktopBrowserScope(workspaceId, profile), { enabled });
  useEffect(() => {
    if (!enabled) return;
    return subscribeBrowserReveals(client, reveal => applyReveal(client, shell, reveal));
  }, [client, enabled, shell]);
}
