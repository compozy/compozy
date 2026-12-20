import { useLocale } from "@compozy/i18n/react";
import { shallowEqual } from "@xstate/store";
import { useEffect } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  BrowserApiError,
  useBrowserTab,
  pendingBrowserAnnotationsStore,
  type BrowserWindowAppProps,
} from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { getSessionDisplayTitle, useSessionCatalog } from "@/systems/session";
import {
  focusedWorkspaceSelector,
  type DataScope,
  useActiveWorkspace,
  useWindowDataWorkspace,
  useWindowBindingSearch,
  USER_SCOPE_SELECTOR,
} from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { matchBrowserInstance, matchSessionInstance } from "../../../lib/app-catalog";
import { browserTabTarget } from "../../../lib/browser-open-target";
import { sessionWindowRouteComputer } from "../../../lib/session-window-identity";

function browserWindowMode(pathname: string): Pick<BrowserWindowAppProps, "mode" | "tabId"> {
  const tabId = matchBrowserInstance(pathname);
  if (tabId) return { mode: "tab", tabId };
  return { mode: pathname === "/browser/journal" ? "journal" : "start" };
}

export function useBrowserWindowController(windowId: string) {
  const { coordinator } = useOsShell();
  const route = useDesktop(state => state.windows[windowId]?.route);
  const computerId = sessionWindowRouteComputer(route);
  const windowScope = useWindowDataWorkspace();
  const { focus, pending } = useActiveWorkspace();
  const workspace = windowScope?.kind === "all" ? (pending ? null : focus) : windowScope;
  const workspaceId = focusedWorkspaceSelector(workspace);
  const binding = useWindowBindingSearch();
  const search = {
    ...(windowScope?.kind === "all" ? { workspace: workspaceId } : binding),
    ...(isRemoteComputerId(computerId) ? { computer: computerId } : {}),
  };
  const { destination: profile, aggregate } = useProfileReadScope();
  const scope = { workspaceId, computerId, profile };
  const view = browserWindowMode(route?.pathname ?? "/browser");
  const tab = useBrowserTab(scope, view.tabId ?? "");
  // Restore belongs to the daemon. A desktop tab can report missing before its first attachment.
  const retired =
    tab.data?.tab_id === view.tabId &&
    tab.error instanceof BrowserApiError &&
    tab.error.code === "browser_tab_not_found";
  useEffect(() => {
    if (view.tabId && retired) void coordinator.userClose(windowId, true);
  }, [coordinator, view.tabId, retired, windowId]);
  const { sessions, targetSessionId, onOpenSession } = useBrowserSessions(
    workspace,
    profile,
    computerId,
    view.mode === "tab"
  );
  function openStatic(pathname: string) {
    void coordinator.userOpen({
      app: "browser",
      route: { pathname, search },
      forceNewInstance: true,
    });
  }
  return {
    ...scope,
    ...view,
    readOnly: aggregate,
    sessions,
    targetSessionId,
    onOpenSession,
    onOpenStart: () => openStatic("/browser"),
    onOpenJournal: () => openStatic("/browser/journal"),
    onReveal: async () => {
      await coordinator.userFocus(windowId);
    },
    onOpenTab: tabId => {
      const target = browserTabTarget(tabId, search);
      if (target) void coordinator.userOpen(target);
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

function useBrowserSessions(
  workspace: DataScope | null,
  profile: string,
  computerId: ComputerId,
  enabled: boolean
) {
  const locale = useLocale();
  const jump = useAttentionJump();
  const workspaceId = focusedWorkspaceSelector(workspace);
  const catalog = useSessionCatalog(
    workspace,
    { archive: "exclude", limit: 100 },
    enabled && Boolean(workspaceId),
    { computerId, facets: false, lens: { profile } }
  );
  const { hasMore, paging, failed, loadMore } = catalog;
  useEffect(() => {
    if (enabled && workspaceId && hasMore && !paging && !failed) loadMore();
  }, [enabled, workspaceId, hasMore, paging, failed, loadMore]);

  const recent = useDesktop(state => {
    const ids: string[] = [];
    for (const id of state.client?.focusOrder ?? []) {
      const win = state.windows[id];
      if (win?.app !== "session" || sessionWindowRouteComputer(win.route) !== computerId) continue;
      const sessionId = matchSessionInstance(win.route.pathname);
      if (sessionId) ids.push(sessionId);
    }
    return ids;
  }, shallowEqual);
  const candidates = catalog.placeholder ? [] : catalog.sessions;
  const open = new Set(recent);
  const sessions = candidates.flatMap(session =>
    session.state === "active" || session.state === "starting" || open.has(session.id)
      ? [{ id: session.id, title: getSessionDisplayTitle(session, undefined, locale) }]
      : []
  );
  const targetSessionId = recent.find(id => sessions.some(session => session.id === id));
  function onOpenSession(sessionId: string) {
    jump({
      sessionId,
      workspaceId: workspaceId === USER_SCOPE_SELECTOR ? "" : workspaceId,
      computerId,
      agentName: candidates.find(session => session.id === sessionId)?.agent_name,
    });
  }
  return { sessions, targetSessionId, onOpenSession };
}
