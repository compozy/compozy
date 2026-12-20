import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";

import { useBrowserDevServers, useBrowserTabs, type BrowserScope } from "@/systems/browser";
import { normalizeComputerId } from "@/lib/computer-scope";
import { useDesktop, useOsShell } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "./use-open-session-browser";

export interface SessionBrowserProps {
  scope: BrowserScope;
  sessionId: string;
  readOnly: boolean;
}

export function useSessionBrowserActions({
  scope,
  sessionId,
  windowId,
  readOnly,
}: SessionBrowserProps & { windowId: string }) {
  const locale = useLocale();

  const { coordinator } = useOsShell();
  const peer = useDesktop(state => {
    const source = state.windows[windowId];
    if (!source?.inSplit) return null;
    return (
      Object.values(state.windows).find(win => {
        if (win.tabId !== source.tabId || !win.route.pathname.startsWith("/browser")) return false;
        const { search } = win.route;
        const computer = typeof search.computer === "string" ? search.computer : undefined;
        return (
          search.workspace === scope.workspaceId &&
          normalizeComputerId(computer) === normalizeComputerId(scope.computerId)
        );
      })?.id ?? null
    );
  });
  const label = peer
    ? m.session_actions_close_browser_split({}, { locale })
    : m.session_actions_open_browser_split({}, { locale });
  const canOperate = !useProfileReadScopeParams().all_profiles && !readOnly;
  const openBrowser = useOpenSessionBrowser(scope);
  const [showPicker, setShowPicker] = useState(false);
  const servers = useBrowserDevServers(scope, Boolean(openBrowser) && canOperate);
  const { open } = useBrowserTabs(scope, false);
  if (!openBrowser) return null;
  const available = servers.data?.servers?.filter(server => server.session_id === sessionId) ?? [];
  const single = available.length === 1 ? available[0] : undefined;
  const openServer = (url: string) => {
    setShowPicker(false);
    open.mutate(
      {
        url,
        browser_profile: "default",
        ephemeral: false,
        reuse_existing: true,
        reveal: false,
        runtime: "auto",
        viewport: { mode: "fill", width: 0, height: 0 },
      },
      {
        onSuccess: result => openBrowser("tab_id" in result ? result.tab_id : undefined),
        onError: error => toast.error(error.message),
      }
    );
  };
  const toggleSplit = () => {
    if (peer) void coordinator.userClose(peer);
    else openBrowser();
  };
  return {
    label,
    split: Boolean(peer),
    toggleSplit,
    canOperate,
    available,
    single,
    opening: open.isPending,
    openServer,
    showPicker,
    setShowPicker,
  };
}
