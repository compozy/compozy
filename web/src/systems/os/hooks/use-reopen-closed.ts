import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useQueryClient } from "@tanstack/react-query";

import { notifyUser } from "@/lib/user-feedback";
import { reopenLastBrowserTab } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";

import { browserWindowCommands } from "../lib/browser-window-commands";
import { browserHomeRoute } from "../lib/browser-window-identity";
import { browserHomeScope } from "../lib/browser-window-scope";
import { browserWindowsStore } from "../stores/browser-windows-store";
import { useOsShell } from "./use-os-shell";

/**
 * Returns what the operator closed last: a page of the Browser on screen, a Browser that closed
 * with its last page on this desktop and in this profile, else a window.
 */
export function useReopenClosed() {
  const { coordinator, manager } = useOsShell();
  const client = useQueryClient();
  const { destination: profile } = useProfileReadScope();
  return (focusedWindowId: string | null) => {
    const browser = browserWindowCommands(focusedWindowId);
    if (browser) {
      browser.reopenPage();
      return;
    }
    const { lastClose, closeSequence } = browserWindowsStore.getSnapshot().context;
    const partition = manager.getState().client?.workspaceId ?? null;
    if (!lastClose || lastClose.partition !== partition || lastClose.profile !== profile) {
      void manager.reopenWindow().completion;
      return;
    }
    const { home } = lastClose;
    browserWindowsStore.trigger.closeRestored();
    void lastClose.canReopenPage
      .then(canReopenPage =>
        canReopenPage
          ? reopenLastBrowserTab(client, browserHomeScope(home, profile), home.sessionId)
          : null
      )
      .then(async tab => {
        // A new close now owns the top of the desktop history. Keep this request
        // on the original Browser and leave the newer window for the next shortcut.
        if (tab || browserWindowsStore.getSnapshot().context.closeSequence !== closeSequence) {
          await coordinator.userOpen({
            app: "browser",
            route: browserHomeRoute(home, tab?.tab_id),
          });
          return;
        }
        // A private page or a page that stayed open needs only the window.
        await manager.reopenWindow().completion;
      })
      .catch(() =>
        notifyUser({
          message: m.browser_could_not_reopen_the_tab({}, { locale: getLocale() }),
          tone: "error",
        })
      );
  };
}
