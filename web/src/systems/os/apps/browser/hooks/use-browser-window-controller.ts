import { isRemoteComputerId } from "@/lib/computer-scope";
import { pendingBrowserAnnotationsStore, type BrowserWindowAppProps } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { getSessionDisplayTitle, useSessionCatalog } from "@/systems/session";
import {
  focusedWorkspaceSelector,
  useWindowDataWorkspace,
  useWindowBindingSearch,
  USER_SCOPE_SELECTOR,
} from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { matchBrowserInstance, matchSessionInstance } from "../../../lib/app-catalog";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";

export function browserWindowMode(pathname: string): Pick<BrowserWindowAppProps, "mode" | "tabId"> {
  const tabId = matchBrowserInstance(pathname);
  if (tabId) return { mode: "tab", tabId };
  return { mode: pathname === "/browser/journal" ? "journal" : "start" };
}

export function useBrowserWindowController(windowId: string) {
  const { coordinator } = useOsShell();
  const jump = useAttentionJump();
  const route = useDesktop(state => state.windows[windowId]?.route);
  const computerId = sessionWindowRouteComputer(route);
  const workspace = useWindowDataWorkspace();
  const workspaceId = focusedWorkspaceSelector(workspace);
  const binding = useWindowBindingSearch();
  const search = {
    ...binding,
    ...(isRemoteComputerId(computerId) ? { computer: computerId } : {}),
  };
  const { destination: profile, aggregate } = useProfileReadScope();
  const scope = { workspaceId, computerId, profile };
  const catalog = useSessionCatalog(
    workspace,
    { archive: "exclude", limit: 100 },
    Boolean(workspaceId),
    {
      computerId,
      facets: false,
      lens: { profile },
    }
  );
  const sessions = catalog.sessions.map(session => ({
    id: session.id,
    title: getSessionDisplayTitle(session),
  }));
  const targetSessionId = useDesktop(state => {
    for (const id of state.client?.focusOrder ?? []) {
      const win = state.windows[id];
      if (win?.app !== "session" || sessionWindowRouteComputer(win.route) !== computerId) continue;
      const sessionId = matchSessionInstance(win.route.pathname);
      if (sessionId && sessions.some(session => session.id === sessionId)) return sessionId;
    }
    return undefined;
  });
  function onOpenSession(sessionId: string) {
    jump({
      sessionId,
      workspaceId: workspaceId === USER_SCOPE_SELECTOR ? "" : workspaceId,
      computerId,
      agentName: catalog.sessions.find(session => session.id === sessionId)?.agent_name,
    });
  }
  function openStatic(pathname: string) {
    void coordinator.userOpen({
      app: "browser",
      route: { pathname, search },
      forceNewInstance: true,
    });
  }
  return {
    ...scope,
    ...browserWindowMode(route?.pathname ?? "/browser"),
    readOnly: aggregate,
    sessions,
    targetSessionId,
    onOpenSession,
    onOpenStart: () => openStatic("/browser"),
    onOpenJournal: () => openStatic("/browser/journal"),
    onOpenTab: tabId => {
      const pathname = "/browser/" + tabId;
      if (matchBrowserInstance(pathname)) {
        void coordinator.userOpen({
          app: "browser",
          instanceKey: tabId,
          route: { pathname, search },
        });
      }
    },
    onOpenSettings: () => {
      void coordinator.userOpen({
        app: "settings",
        route: { pathname: "/settings/browser", search },
      });
    },
    onOpenVault: () => {
      void coordinator.userOpen({
        app: "vault",
        route: { pathname: "/vault", search: { ...search, namespace: "browser" } },
      });
    },
    onSendAnnotation: ({ annotation, targetSessionId }) => {
      pendingBrowserAnnotationsStore.add({ ...scope, annotation, targetSessionId });
      onOpenSession(targetSessionId);
    },
  } satisfies BrowserWindowAppProps;
}
