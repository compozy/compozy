import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { normalizeComputerId } from "@/lib/computer-scope";
import {
  browserQueries,
  cachedBrowserTab,
  type BrowserHomeId,
  type BrowserScope,
} from "@/systems/browser";
import { useOpenBrowserHome } from "@/systems/os";

/**
 * Opens a Browser beside the session: the one that has the page, else the one of `home`. Null
 * outside the desktop shell and without a workspace.
 */
export function useOpenSessionBrowser(scope: BrowserScope, home: BrowserHomeId = "") {
  const locale = useLocale();
  const client = useQueryClient();
  const openHome = useOpenBrowserHome();
  if (!openHome || !scope.workspaceId) return null;

  const pageHome = async (tabId: string) => {
    const tab =
      cachedBrowserTab(client, scope, tabId) ??
      // A page that is gone opens the Browser of `home`. The daemon selects its next page or Start.
      (await client.fetchQuery(browserQueries.tab(scope, tabId)).catch(() => undefined));
    return tab?.home_session_id ?? home;
  };
  const open = async (tabId?: string) => {
    const sessionId = tabId ? await pageHome(tabId) : home;
    await openHome(
      {
        workspaceId: scope.workspaceId,
        computerId: normalizeComputerId(scope.computerId),
        sessionId,
      },
      { tabId, placement: "split", profile: scope.profile }
    );
  };
  return (tabId?: string) =>
    void open(tabId).catch(() =>
      toast.error(m.session_actions_could_not_open_browser({}, { locale }))
    );
}
