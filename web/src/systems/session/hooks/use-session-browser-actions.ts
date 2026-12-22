import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { toast } from "@compozy/ui";

import {
  useBrowserDevServers,
  useBrowserHomeTabs,
  useBrowserTabs,
  type BrowserScope,
} from "@/systems/browser";
import { normalizeComputerId } from "@/lib/computer-scope";
import { browserHomeWindows, useDesktop, useOsShell } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "./use-open-session-browser";

export interface SessionBrowserProps {
  scope: BrowserScope;
  sessionId: string;
  /** The session whose Browser this one shares: the topmost parent of a subagent, else itself. */
  homeSessionId?: string;
  readOnly: boolean;
}

export function useSessionBrowserActions({
  scope,
  sessionId,
  homeSessionId = sessionId,
  readOnly,
}: SessionBrowserProps & { windowId: string }) {
  const locale = useLocale();
  const { coordinator } = useOsShell();
  const { tabs } = useBrowserHomeTabs(scope, sessionId);
  // The daemon names the home on each tab. Without a tab, the session's own lineage does.
  const home = tabs[0]?.home_session_id || homeSessionId;
  const shown = useDesktop(
    state =>
      browserHomeWindows(state.windows, state.client?.workspaceId, {
        workspaceId: scope.workspaceId,
        computerId: normalizeComputerId(scope.computerId),
        sessionId: home,
      }).find(window => window.shown && window.desktopId === state.activeDesktopId)?.id ?? null
  );
  const canOperate = !useProfileReadScopeParams().all_profiles && !readOnly;
  const openBrowser = useOpenSessionBrowser(scope, home);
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
        session_id: home,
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
    if (shown) void coordinator.userClose(shown);
    else openBrowser();
  };
  return {
    label:
      shown === null
        ? m.session_actions_open_browser_split({}, { locale })
        : m.session_actions_close_browser_split({}, { locale }),
    split: shown !== null,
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
