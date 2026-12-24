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
import { browserRevealHome, decideBrowserReveal } from "../lib/browser-reveal";
import { browserHomeKey } from "../lib/browser-window-identity";
import type { OsWindow } from "../lib/os-types";
import { desktopBrowserScope } from "../lib/browser-window-scope";
import { browserWindowsStore, shownPage } from "../stores/browser-windows-store";

/** A desktop page and all that covers it are drawn outside their window, in their own layers. */
function holdsKeyboard(window: OsWindow, tabId: string | undefined) {
  const focused = document.activeElement;
  if (!focused || focused === document.body) return false;
  if (focused.closest(`[data-window-id="${CSS.escape(window.id)}"]`)) return true;
  if (tabId === undefined) return false;
  const id = CSS.escape(tabId);
  return focused.closest(`[data-browser-guest="${id}"], [data-browser-layer="${id}"]`) !== null;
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
