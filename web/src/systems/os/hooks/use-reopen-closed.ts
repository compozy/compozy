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
 * with its last page, else a window.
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
    const { emptied } = browserWindowsStore.getSnapshot().context;
    if (!emptied) {
      void manager.reopenWindow().completion;
      return;
    }
    browserWindowsStore.trigger.emptiedRestored();
    void reopenLastBrowserTab(client, browserHomeScope(emptied, profile), emptied.sessionId)
      .then(tab => {
        if (tab)
          return coordinator.userOpen({
            app: "browser",
            route: browserHomeRoute(emptied, tab.tab_id),
          });
      })
      .catch(() =>
        notifyUser({
          message: m.browser_could_not_reopen_the_tab({}, { locale: getLocale() }),
          tone: "error",
        })
      );
  };
}
