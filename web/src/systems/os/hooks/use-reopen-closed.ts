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
    const { emptied } = browserWindowsStore.getSnapshot().context;
    const partition = manager.getState().client?.workspaceId ?? null;
    if (!emptied || emptied.partition !== partition || emptied.profile !== profile) {
      void manager.reopenWindow().completion;
      return;
    }
    const { home } = emptied;
    browserWindowsStore.trigger.emptiedRestored();
    void reopenLastBrowserTab(client, browserHomeScope(home, profile), home.sessionId)
      .then(async tab => {
        if (tab) {
          await coordinator.userOpen({
            app: "browser",
            route: browserHomeRoute(home, tab.tab_id),
          });
          return;
        }
        // A private page does not return, so the press goes to the last closed window.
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
