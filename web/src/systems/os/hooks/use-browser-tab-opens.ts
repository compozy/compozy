import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import {
  browserQueries,
  isBrowserTabRead,
  readAttachingView,
  type BrowserTab,
} from "@/systems/browser";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { OsShellHandle } from "../contexts/os-shell-context";
import { subscribeBrowserTabOpen, type BrowserTabOpen } from "../lib/browser-open-target";
import { browserHomeWindow } from "../lib/browser-reveal";
import { browserHomeKey, browserHomeRoute, type BrowserHome } from "../lib/browser-window-identity";
import { browserHomeScope } from "../lib/browser-window-scope";
import { browserWindowsStore } from "../stores/browser-windows-store";
import { shownPage } from "./use-browser-reveals";

function isShown(shell: OsShellHandle, tabId: string) {
  return Object.values(shell.manager.getState().windows).some(
    window => window.app === "browser" && shownPage(window) === tabId
  );
}

/** Shows a new page in the Browser of its home. No window gets the focus or a new route. */
function showPage(
  shell: OsShellHandle,
  home: BrowserHome,
  { tab_id: tabId, opener_tab_id: openerId }: BrowserTab
) {
  const state = shell.manager.getState();
  const window = browserHomeWindow(home, { state, partition: state.client?.workspaceId ?? null });
  if (window) {
    browserWindowsStore.trigger.pageRevealed({
      windowId: window.id,
      tabId,
      pathname: window.route.pathname,
      // The window leaves the opener now, so it does not get the opener's own message.
      openerId: openerId && shownPage(window) === openerId ? openerId : undefined,
    });
    return;
  }
  if (state.activeDesktopId === null) return;
  shell.manager.openInBackground({
    app: "browser",
    instanceKey: browserHomeKey(home),
    route: browserHomeRoute(home, tabId),
    desktopId: state.activeDesktopId,
  });
}

/**
 * Gives a page that the operator opens a window to attach to, while the daemon waits for it. The
 * message also comes for a page that returns. That page attaches where it shows, or it sleeps. A
 * page that wakes gets its view here, because its window can mount after this message.
 */
async function receiveTabOpen(
  client: QueryClient,
  shell: OsShellHandle,
  { tabId, workspaceId }: BrowserTabOpen,
  profile: string,
  isCurrent: () => boolean
) {
  const place = { workspaceId, computerId: LOCAL_COMPUTER_ID };
  const scope = browserHomeScope({ ...place, sessionId: "" }, profile);
  const waking = isBrowserTabRead(client, scope, tabId);
  if (!waking && isShown(shell, tabId)) return;
  const read = waking
    ? readAttachingView(client, scope, tabId)
    : client.fetchQuery({ ...browserQueries.tab(scope, tabId), staleTime: 0 });
  const tab = await read.catch(() => undefined);
  // The answer to the open can show the page before this read ends.
  if (tab?.attach_cause !== "open" || !isCurrent() || isShown(shell, tabId)) return;
  showPage(shell, { ...place, sessionId: tab.home_session_id }, tab);
}

/** Follows the desktop app's requests for a page. */
export function useBrowserTabOpens(
  shell: OsShellHandle,
  { profile, enabled }: { profile: string; enabled: boolean }
) {
  const client = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    let current = true;
    const stop = subscribeBrowserTabOpen(
      tab => void receiveTabOpen(client, shell, tab, profile, () => current)
    );
    return () => {
      current = false;
      stop?.();
    };
  }, [client, enabled, profile, shell]);
}
